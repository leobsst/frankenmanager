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
}

// Of returns the secrets kept in s.
func Of(s *store.Store) *Service { return &Service{Store: s, Vault: vault.New(s)} }

// Set stores secrets, all or none.
func (s *Service) Set(values map[Ref]string) error {
	var list []store.Secret
	for ref, value := range values {
		if err := ref.Check(); err != nil {
			return err
		}
		sealed, err := s.Vault.Seal(env.SecretName(ref.Project, ref.Name), value)
		if err != nil {
			return err
		}
		if !vault.Sealed(sealed) {
			// Never in clear, whatever the passwords of the configuration are
			return i18n.NewError("The encryption is off: run 'frankenmanager encryption encrypt' first, without sudo.")
		}
		list = append(list, store.Secret{Project: ref.Project, Name: ref.Name, Value: sealed})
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
		i := slices.IndexFunc(list, func(v store.Secret) bool { return v.Project == ref.Project && v.Name == ref.Name })
		if i < 0 {
			if !slices.Contains(missing, ref) {
				missing = append(missing, ref)
			}
			continue
		}
		if values[ref], err = s.Vault.Open(env.SecretName(ref.Project, ref.Name), list[i].Value); err != nil {
			return nil, nil, err
		}
	}
	return values, missing, nil
}
