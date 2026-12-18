package clones

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/leobsst/frankenmanager/internal/core/caddyfile"
	"github.com/leobsst/frankenmanager/internal/core/compose"
	"github.com/leobsst/frankenmanager/internal/core/dotenv"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// The .env files a clone adapts. The others (.env.testing...) are copied as
// they are. The local one overrides the other.
const (
	envFile      = ".env"
	envFileLocal = ".env.local"
)

// The variables that name a database and its user, by framework.
var (
	databaseKeys = []string{"DB_DATABASE", "DB_NAME"}
	userKeys     = []string{"DB_USERNAME", "DB_USER"}
)

// database is a database the configuration of a project names.
type database struct {
	engine string // the server of FrankenManager it is on
	name   string
	user   string
}

// project is what adapting the .env files of a directory depends on.
type project struct {
	env *env.Env
	// sourceHost and host are the hosts of the source and of the clone
	sourceHost, host string
	// sourceTop and top are the top directories of the source and of the
	// clone, dir is the one of these files in the clone
	sourceTop, top, dir string
	// suffix tells the databases of the clone from those of the source
	suffix string
	// served is set for the project the host serves: the others of the
	// repository have a host of their own
	served bool
	// laravel, horizon and sqlite tell what the project uses, sqlite being
	// the default database file of Laravel
	laravel, horizon, sqlite bool
	// sameDatabase keeps the databases of the source
	sameDatabase bool
}

// adapted is what adapting the .env files of a directory found.
type adapted struct {
	// databases are to be created, files are the SQLite ones
	databases []database
	files     []string
	warnings  []string
}

// adapt edits the .env files of a directory, by name, so that the clone runs
// next to its source: its own address, databases and cache keys.
func (p project) adapt(files map[string]*dotenv.File) adapted {
	var res adapted
	// The local file first: it overrides the other
	var present []*dotenv.File
	for _, name := range []string{envFileLocal, envFile} {
		if f := files[name]; f != nil {
			present = append(present, f)
		}
	}
	if len(present) == 0 {
		return res
	}
	get := func(keys ...string) string {
		for _, f := range present {
			for _, k := range keys {
				if v, ok := f.Get(k); ok {
					return v
				}
			}
		}
		return ""
	}
	edit := func(fn func(key, value string) string) {
		for _, f := range present {
			f.Edit(fn)
		}
	}
	// missing are the variables no file sets
	var missing [][2]string
	set := func(key, value string) {
		found := false
		for _, f := range present {
			found = f.Set(key, value) || found
		}
		if !found {
			missing = append(missing, [2]string{key, value})
		}
	}

	if url := get("APP_URL"); p.served && url != "" && !strings.Contains(url, "$") && replaceHost(url, p.sourceHost, p.host) == url {
		// http://localhost, or an alternate host of the source
		set("APP_URL", "https://"+p.host)
	}
	edit(func(_, v string) string { return replaceHost(v, p.sourceHost, p.host) })

	if !p.sameDatabase {
		p.adaptDatabase(&res, get, set)
		p.adaptURLs(&res, edit)
	}

	slug := slugify(caddyfile.SimpleDomain(p.host))
	switch {
	case p.laravel:
		set("REDIS_PREFIX", slug+"_database_")
		set("CACHE_PREFIX", slug+"_cache_")
		if p.horizon || get("HORIZON_PREFIX") != "" {
			set("HORIZON_PREFIX", slug+"_horizon:")
		}
	case get("REDIS_URL", "REDIS_HOST") != "":
		res.warnings = append(res.warnings, i18n.T("The clone uses the same Redis as its source: give it another database number or key prefix."))
	}
	if bucket := get("AWS_BUCKET", "S3_BUCKET"); bucket != "" {
		res.warnings = append(res.warnings, i18n.Tf("The clone uses the same S3 bucket as its source: %s", bucket))
	}

	present[len(present)-1].Add(i18n.T("Added by FrankenManager for this clone"), missing)
	return res
}

// adaptDatabase names another database in the DB_* variables.
func (p project) adaptDatabase(res *adapted, get func(...string) string, set func(key, value string)) {
	connection, name := strings.ToLower(get("DB_CONNECTION")), get(databaseKeys...)
	if connection == "sqlite" || connection == "" && name == "" {
		p.adaptSQLite(res, connection, name, set)
		return
	}
	if name == "" && !p.laravel {
		return
	}
	switch connection {
	case "", "mysql", "mariadb", "pgsql", "postgres", "postgresql":
	default:
		res.warnings = append(res.warnings, i18n.Tf("The clone uses the same database as its source: FrankenManager does not handle DB_CONNECTION=%s.", connection))
		return
	}
	if name == "" {
		name = "laravel" // its default
	}
	db := database{engine: p.server(connection, get("DB_HOST"), get("DB_PORT")), name: p.rename(name), user: get(userKeys...)}
	named := false
	for _, key := range databaseKeys {
		if get(key) != "" {
			set(key, db.name)
			named = true
		}
	}
	if !named {
		set(databaseKeys[0], db.name)
	}
	p.addDatabase(res, db)
}

// addDatabase records a database to create, or warns when it is not on a
// server of FrankenManager. The clone keeps its new name then: it fails to
// connect rather than writing in the database of its source.
func (p project) addDatabase(res *adapted, db database) {
	switch {
	case db.engine == "":
		res.warnings = append(res.warnings, i18n.Tf("The database '%s' of the clone was not created: its server is not one of FrankenManager. "+
			"Create it, or use the one of the source with --same-database.", db.name))
	case !slices.ContainsFunc(res.databases, func(o database) bool { return o.engine == db.engine && o.name == db.name }):
		res.databases = append(res.databases, db)
	}
}

// adaptSQLite gives the clone a database file of its own.
func (p project) adaptSQLite(res *adapted, connection, name string, set func(key, value string)) {
	switch {
	case name == ":memory:" || strings.Contains(name, "$"):
	case name == "":
		if p.laravel && (connection == "sqlite" || p.sqlite) {
			res.files = append(res.files, filepath.Join(p.dir, "database", "database.sqlite"))
		}
	case !filepath.IsAbs(filepath.FromSlash(name)):
		if file := filepath.Join(p.dir, filepath.FromSlash(name)); isUnder(file, p.top) {
			res.files = append(res.files, file)
		}
	default:
		rel, err := filepath.Rel(p.sourceTop, filepath.FromSlash(name))
		if err != nil || !filepath.IsLocal(rel) {
			res.warnings = append(res.warnings, i18n.Tf("The clone uses the same database as its source: %s", name))
			return
		}
		file := filepath.Join(p.top, rel)
		set(databaseKeys[0], filepath.ToSlash(file))
		res.files = append(res.files, file)
	}
}

// databaseURLRe matches the address of a database: scheme, user, host, port
// and name.
var databaseURLRe = regexp.MustCompile(`^(mysql|mariadb|postgres|postgresql|pgsql)2?://(?:([^:@/]*)(?::[^/]*)?@)?(\[[^\]]*\]|[^:/@]*)(?::([0-9]+))?/([^/?#]+)`)

// adaptURLs names another database in the values that are the address of
// one (DATABASE_URL...).
func (p project) adaptURLs(res *adapted, edit func(func(key, value string) string)) {
	edit(func(_, v string) string {
		m := databaseURLRe.FindStringSubmatchIndex(v)
		if m == nil || strings.Contains(v[m[10]:m[11]], "$") {
			return v // named by another variable
		}
		part := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return v[m[2*i]:m[2*i+1]]
		}
		db := database{engine: p.server(part(1), part(3), part(4)), name: p.rename(part(5)), user: part(2)}
		p.addDatabase(res, db)
		return v[:m[10]] + db.name + v[m[11]:]
	})
}

// rename returns the name of the database of the clone, valid everywhere.
func (p project) rename(name string) string {
	if strings.Contains(name, "$") {
		name = caddyfile.SimpleDomain(p.sourceHost)
	}
	const maxLen = 63
	base, suffix := slugify(name), "_"+p.suffix
	if len(base)+len(suffix) > maxLen {
		base = base[:maxLen-len(suffix)]
	}
	return base + suffix
}

// server returns the engine of the server of FrankenManager a connection
// reaches, "" when it is another one.
func (p project) server(connection, host, port string) string {
	postgresql := strings.HasPrefix(connection, "p")
	matches := func(engine string) bool {
		return slices.Contains(p.env.DBEngines(), engine) && (connection == "" || postgresql == (engine == "postgresql"))
	}
	for engine, container := range compose.DBContainers {
		if host == container && matches(engine) {
			return engine
		}
	}
	switch host {
	case "", "127.0.0.1", "localhost", "[::1]", "::1", "host.docker.internal":
	default:
		return ""
	}
	if port == "" {
		if port = "3306"; postgresql {
			port = "5432"
		}
	}
	for _, s := range [][2]string{{"mariadb", "DB_PORT"}, {"mysql", "MYSQL_PORT"}, {"postgresql", "POSTGRES_PORT"}} {
		if matches(s[0]) && p.env.Get(s[1]) == port {
			return s[0]
		}
	}
	return ""
}

var notSlug = regexp.MustCompile(`[^A-Za-z0-9]+`)

// slugify returns s with its letters and digits only, separated by _.
func slugify(s string) string { return strings.Trim(notSlug.ReplaceAllString(s, "_"), "_") }

// replaceHost replaces a host by another in a value, where it stands for
// that host: neither in a longer name (its subdomains are other hosts), nor
// in an e-mail address. A leading dot (.blog.test, the domain of a cookie)
// stands for it.
func replaceHost(value, from, to string) string {
	isName := func(i int) bool {
		if i < 0 || i >= len(value) {
			return false
		}
		c := value[i] | 0x20
		return 'a' <= c && c <= 'z' || '0' <= value[i] && value[i] <= '9' || value[i] == '-' || value[i] == '_'
	}
	var b strings.Builder
	last := 0
	for i := 0; i+len(from) <= len(value); i++ {
		end := i + len(from)
		if !strings.EqualFold(value[i:end], from) {
			continue
		}
		before := isName(i-1) || i > 0 && (value[i-1] == '@' || value[i-1] == '.' && isName(i-2))
		after := isName(end) || end < len(value) && value[end] == '.' && isName(end+1)
		if before || after {
			continue
		}
		b.WriteString(value[last:i] + to)
		last, i = end, end-1
	}
	return b.String() + value[last:]
}

// isUnder reports whether p is in root, lexically.
func isUnder(p, root string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && filepath.IsLocal(rel)
}
