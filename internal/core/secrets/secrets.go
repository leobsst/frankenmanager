// Package secrets keeps the secrets of the projects, encrypted in db.sqlite,
// and writes their .env files from a template that only names them: the
// template can be committed.
//
//	# .env.fkm
//	APP_NAME=Blog
//	APP_KEY=fkm://blog/APP_KEY
//	STRIPE_SECRET=fkm://shared/STRIPE_SECRET
package secrets

import (
	"regexp"
	"slices"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/store"
	"github.com/leobsst/frankenmanager/internal/core/vault"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// Shared is the project of the secrets several projects use.
const Shared = "shared"

const (
	projectPattern = `[a-z0-9](?:[a-z0-9._-]*[a-z0-9])?`
	namePattern    = `[A-Za-z_][A-Za-z0-9_]*`
	// scheme starts a reference to a secret
	scheme = "fkm://"
)

var (
	projectRe = regexp.MustCompile(`^` + projectPattern + `$`)
	nameRe    = regexp.MustCompile(`^` + namePattern + `$`)
)

// Ref names a secret.
type Ref struct{ Project, Name string }

func (r Ref) String() string { return scheme + r.Project + "/" + r.Name }

// Check refuses a reference a template could not hold.
func (r Ref) Check() error {
	if err := CheckProject(r.Project); err != nil {
		return err
	}
	if !nameRe.MatchString(r.Name) {
		return i18n.Errorf("Invalid secret name '%s': letters, digits and _, as a variable of a .env file.", r.Name)
	}
	return nil
}

// CheckProject refuses the name of a project a template could not hold.
func CheckProject(name string) error {
	if !projectRe.MatchString(name) {
		return i18n.Errorf("Invalid project name '%s': lowercase letters, digits, '.', '_' and '-'.", name)
	}
	return nil
}

// ProjectName makes the name of a project from the one of its directory, ""
// when nothing of it can be used.
func ProjectName(dir string) string {
	name := regexp.MustCompile(`[^a-z0-9._-]+`).ReplaceAllString(strings.ToLower(dir), "-")
	return strings.Trim(name, "._-")
}

// Service reads and writes the secrets.
type Service struct {
	Store *store.Store
	Vault *vault.Vault
	// Clone is the host of the clone they are for, "" for none: it has those
	// of its source, but those it replaces
	Clone string
}

// space is the project a secret is stored under, for a clone only or for all.
func space(project, clone string) string {
	if clone == "" {
		return project
	}
	return project + "@" + clone
}

// Owner returns the project of a stored secret, and the clone it is only for.
func Owner(v store.Secret) (project, clone string) {
	project, clone, _ = strings.Cut(v.Project, "@")
	return project, clone
}

// Of returns the secrets kept in s.
func Of(s *store.Store) *Service { return &Service{Store: s, Vault: vault.New(s)} }

// Set stores secrets, all or none, for the clone only or for all.
func (s *Service) Set(values map[Ref]string, cloneOnly bool) error {
	clone := ""
	if cloneOnly {
		clone = s.Clone
	}
	return s.set(values, clone)
}

func (s *Service) set(values map[Ref]string, clone string) error {
	var list []store.Secret
	for ref, value := range values {
		if err := ref.Check(); err != nil {
			return err
		}
		project := space(ref.Project, clone)
		sealed, err := s.Vault.Seal(env.SecretName(project, ref.Name), value)
		if err != nil {
			return err
		}
		if !vault.Sealed(sealed) {
			// Never in clear, whatever the passwords of the configuration are
			return i18n.NewError("The encryption is off: run 'frankenmanager encryption encrypt' first, without sudo.")
		}
		list = append(list, store.Secret{Project: project, Name: ref.Name, Value: sealed})
	}
	return s.Store.SetSecrets(list)
}

// Get returns the values of refs, and those that do not exist.
func (s *Service) Get(refs []Ref) (values map[Ref]string, missing []Ref, err error) {
	list, err := s.Store.Secrets()
	if err != nil {
		return nil, nil, err
	}
	values = map[Ref]string{}
	for _, ref := range refs {
		find := func(project string) int {
			return slices.IndexFunc(list, func(v store.Secret) bool { return v.Project == project && v.Name == ref.Name })
		}
		i := find(space(ref.Project, s.Clone))
		if i < 0 {
			i = find(ref.Project)
		}
		if i < 0 {
			if !slices.Contains(missing, ref) {
				missing = append(missing, ref)
			}
			continue
		}
		if values[ref], err = s.Vault.Open(env.SecretName(list[i].Project, ref.Name), list[i].Value); err != nil {
			return nil, nil, err
		}
	}
	return values, missing, nil
}

// Stored returns the value kept for ref, for the clone only or for all,
// without falling back on the one of the source as Get does.
func (s *Service) Stored(ref Ref, cloneOnly bool) (value string, found bool, err error) {
	list, err := s.Store.Secrets()
	if err != nil {
		return "", false, err
	}
	project := ref.Project
	if cloneOnly {
		project = space(project, s.Clone)
	}
	i := slices.IndexFunc(list, func(v store.Secret) bool { return v.Project == project && v.Name == ref.Name })
	if i < 0 {
		return "", false, nil
	}
	value, err = s.Vault.Open(env.SecretName(project, ref.Name), list[i].Value)
	return value, err == nil, err
}

// Remove deletes secrets of a project, for the clone only or for all.
func (s *Service) Remove(project string, names []string, cloneOnly bool) error {
	list, err := s.Store.Secrets()
	if err != nil {
		return err
	}
	if cloneOnly {
		project = space(project, s.Clone)
	}
	for _, name := range names {
		if !slices.ContainsFunc(list, func(v store.Secret) bool { return v.Project == project && v.Name == name }) {
			return i18n.Errorf("There is no secret %s: see 'frankenmanager secrets list'.", Ref{project, name})
		}
	}
	return s.Store.RemoveSecrets(project, names)
}

// CopyClone gives a clone the secrets only another one has: its source.
func (s *Service) CopyClone(from, to string) error {
	list, err := s.Store.Secrets()
	if err != nil {
		return err
	}
	values := map[Ref]string{}
	for _, v := range list {
		project, clone := Owner(v)
		if clone == "" || clone != from {
			continue
		}
		if values[Ref{project, v.Name}], err = s.Vault.Open(env.SecretName(v.Project, v.Name), v.Value); err != nil {
			return err
		}
	}
	return s.set(values, to)
}

// MissingError is raised for a template that names secrets that do not exist.
type MissingError struct{ Refs []Ref }

func (e *MissingError) Error() string {
	var names []string
	for _, r := range e.Refs {
		names = append(names, r.String())
	}
	return i18n.Tf("missing secrets: %s", strings.Join(names, ", "))
}

// Render returns the .env file of a template and how many secrets it names, a
// *MissingError when some do not exist.
func (s *Service) Render(template string) (content string, count int, err error) {
	refs, err := References(template)
	if err != nil {
		return "", 0, err
	}
	values, missing, err := s.Get(refs)
	if err != nil {
		return "", 0, err
	}
	if len(missing) > 0 {
		return "", 0, &MissingError{missing}
	}
	content, err = Render(template, values)
	return content, len(refs), err
}
