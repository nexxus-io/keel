package upgrade_test

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nexxus-io/keel/internal/testsupport/pgtest"
)

// TestTwoProjectsUpgradePermissionAndPreserveData uses two disposable test
// databases and real identity, authorization, organization and audit code.
// The simulated v1.1 adds a permission and migration and changes an existing
// permission prerequisite only in the temporary archive.
func TestTwoProjectsUpgradePermissionAndPreserveData(t *testing.T) {
	if testing.Short() {
		t.Skip("module and database integration test")
	}
	alphaPool := pgtest.Open(t)
	betaPool := pgtest.Open(t)
	alphaDSN := isolatedURL(t, alphaPool)
	betaDSN := isolatedURL(t, betaPool)
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	simRoot := "example.invalid/keel-perm-" + hex.EncodeToString(nonce[:])
	proxy := filepath.Join(base, "proxy")
	for _, version := range []string{"v1.0.0", "v1.1.0"} {
		writeModule(t, proxy, filepath.Join(root, "foundation"), simRoot+"/foundation", version, simRoot, false)
		writeModule(t, proxy, filepath.Join(root, "platform"), simRoot+"/platform", version, simRoot, version == "v1.1.0")
	}
	proxyURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(proxy)}).String()
	defaultProxy := strings.TrimSpace(run(t, root, nil, "go", "env", "GOPROXY"))
	cache := strings.TrimSpace(run(t, root, nil, "go", "env", "GOMODCACHE"))
	cachedProxy := (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(cache, "cache", "download"))}).String()
	env := []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOSUMDB=off", "GOPRIVATE=", "GONOPROXY=", "GOFLAGS=-modcacherw", "GOMODCACHE=" + filepath.Join(base, "module-cache"), "GOPROXY=" + proxyURL + "," + cachedProxy + "," + defaultProxy, "GIN_MODE=release"}
	alpha := makePermissionConsumer(t, base, "alpha", simRoot)
	beta := makePermissionConsumer(t, base, "beta", simRoot)
	alphaEnv := append(append([]string{}, env...), "SIM_TEST_DSN="+alphaDSN)
	betaEnv := append(append([]string{}, env...), "SIM_TEST_DSN="+betaDSN)
	for _, app := range []struct {
		dir string
		env []string
	}{{alpha, alphaEnv}, {beta, betaEnv}} {
		run(t, app.dir, app.env, "go", "mod", "tidy")
		run(t, app.dir, app.env, "go", "run", ".", "init")
		checkSchema(t, app.dir, app.env, "go", "ready")
		checkHost(t, app.dir, app.env, "go", "ready")
		checkPermissionConsumer(t, app.dir, app.env, "unavailable")
		checkUpgradeRole(t, app.dir, app.env, "valid")
		checkUpgradePreview(t, app.dir, app.env, "compatible")
	}
	oldBinary := filepath.Join(base, "alpha-v1")
	run(t, alpha, alphaEnv, "go", "build", "-o", oldBinary, ".")
	alphaBusiness := read(t, filepath.Join(alpha, "internal", "business", "business.go"))
	betaBusiness := read(t, filepath.Join(beta, "internal", "business", "business.go"))
	alphaPermissions := read(t, filepath.Join(alpha, "internal", "business", "permissions.go"))
	betaPermissions := read(t, filepath.Join(beta, "internal", "business", "permissions.go"))
	run(t, alpha, alphaEnv, "go", "get", simRoot+"/platform@v1.1.0")
	checkUpgradePreview(t, alpha, alphaEnv, "incompatible")
	checkUpgradePreview(t, beta, betaEnv, "compatible")
	checkSchema(t, alpha, alphaEnv, "go", "not-ready")
	checkHost(t, alpha, alphaEnv, "go", "not-ready")
	checkSchema(t, beta, betaEnv, "go", "ready")
	run(t, alpha, alphaEnv, "go", "run", ".", "migrate")
	checkSchema(t, alpha, alphaEnv, "go", "ready")
	checkSchema(t, alpha, alphaEnv, oldBinary, "not-ready")
	checkHost(t, alpha, alphaEnv, oldBinary, "not-ready")
	checkPermissionConsumer(t, alpha, alphaEnv, "available")
	checkPermissionConsumer(t, beta, betaEnv, "unavailable")
	checkUpgradeRole(t, alpha, alphaEnv, "stale")
	checkUpgradeRole(t, beta, betaEnv, "valid")
	run(t, alpha, alphaEnv, "go", "run", ".", "role-repair")
	checkUpgradeRole(t, alpha, alphaEnv, "valid")
	checkUpgradePreview(t, alpha, alphaEnv, "compatible")
	checkModuleVersion(t, alpha, alphaEnv, simRoot, "v1.1.0")
	checkModuleVersion(t, beta, betaEnv, simRoot, "v1.0.0")
	run(t, beta, betaEnv, "go", "get", simRoot+"/platform@v1.1.0")
	checkUpgradePreview(t, beta, betaEnv, "incompatible")
	checkSchema(t, beta, betaEnv, "go", "not-ready")
	checkHost(t, beta, betaEnv, "go", "not-ready")
	run(t, beta, betaEnv, "go", "run", ".", "migrate")
	checkSchema(t, beta, betaEnv, "go", "ready")
	checkPermissionConsumer(t, beta, betaEnv, "available")
	checkUpgradeRole(t, beta, betaEnv, "stale")
	run(t, beta, betaEnv, "go", "run", ".", "role-repair")
	checkUpgradeRole(t, beta, betaEnv, "valid")
	checkUpgradePreview(t, beta, betaEnv, "compatible")
	checkModuleVersion(t, beta, betaEnv, simRoot, "v1.1.0")
	if !bytes.Equal(alphaBusiness, read(t, filepath.Join(alpha, "internal", "business", "business.go"))) || !bytes.Equal(betaBusiness, read(t, filepath.Join(beta, "internal", "business", "business.go"))) || !bytes.Equal(alphaPermissions, read(t, filepath.Join(alpha, "internal", "business", "permissions.go"))) || !bytes.Equal(betaPermissions, read(t, filepath.Join(beta, "internal", "business", "permissions.go"))) {
		t.Fatal("upgrade modified consumer business code or permission declarations")
	}
}

func checkHost(t *testing.T, dir string, env []string, command, want string) {
	t.Helper()
	var output string
	if command == "go" {
		output = run(t, dir, env, "go", "run", ".", "hostcheck")
	} else {
		output = run(t, dir, env, command, "hostcheck")
	}
	if !strings.Contains(output, "host="+want) {
		t.Fatalf("unexpected host status: %s", output)
	}
}

func checkSchema(t *testing.T, dir string, env []string, command, want string) {
	t.Helper()
	var output string
	if command == "go" {
		output = run(t, dir, env, "go", "run", ".", "schema")
	} else {
		output = run(t, dir, env, command, "schema")
	}
	if !strings.Contains(output, "schema="+want) {
		t.Fatalf("unexpected schema status: %s", output)
	}
}

func isolatedURL(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	value, err := isolatedDatabaseURL(os.Getenv("KEEL_TEST_DATABASE_URL"), pool.Config().ConnConfig.Database)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func isolatedDatabaseURL(dsn, database string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", fmt.Errorf("dedicated test DSN must be a PostgreSQL URL")
	}
	u.Path = "/" + database
	parsed, err := pgxpool.ParseConfig(u.String())
	if err != nil || parsed.ConnConfig.Database != database {
		return "", fmt.Errorf("test DSN overrides the isolated database name")
	}
	return u.String(), nil
}

func checkPermissionConsumer(t *testing.T, dir string, env []string, want string) {
	t.Helper()
	output := run(t, dir, env, "go", "run", ".", "check")
	if !strings.Contains(output, "permission="+want) || !strings.Contains(output, filepath.Base(dir)+"-custom-business") {
		t.Fatalf("unexpected consumer result: %s", output)
	}
}
func checkUpgradePreview(t *testing.T, dir string, env []string, want string) {
	t.Helper()
	output := run(t, dir, env, "go", "run", ".", "role-preview")
	if !strings.Contains(output, "preview="+want) {
		t.Fatalf("unexpected permission preview: %s", output)
	}
}

func checkUpgradeRole(t *testing.T, dir string, env []string, want string) {
	t.Helper()
	output := run(t, dir, env, "go", "run", ".", "role-check")
	if !strings.Contains(output, "role="+want) {
		t.Fatalf("unexpected role state: %s", output)
	}
}

func checkModuleVersion(t *testing.T, dir string, env []string, root, version string) {
	t.Helper()
	for _, name := range []string{"foundation", "platform"} {
		if got := strings.TrimSpace(run(t, dir, env, "go", "list", "-m", "-f", "{{.Version}}", root+"/"+name)); got != version {
			t.Fatalf("%s selected %s, want %s", name, got, version)
		}
	}
}

func makePermissionConsumer(t *testing.T, base, name, simRoot string) string {
	t.Helper()
	dir := makeConsumer(t, base, name, simRoot)
	write(t, filepath.Join(dir, "main.go"), fmt.Sprintf(permissionConsumerSource, simRoot, simRoot, simRoot, simRoot, simRoot, simRoot, simRoot, name))
	write(t, filepath.Join(dir, "internal", "business", "permissions.go"), fmt.Sprintf(`package business
import "%s/platform/authorization"
func (*Module) PermissionDefinitions() []authorization.PermissionDefinition {
 return []authorization.PermissionDefinition{{Code:"project.read"},{Code:"project.write",Requires:[]string{"project.read"}}}
}
`, simRoot))
	return dir
}

// Errors intentionally report only the failed step: no connection details,
// password, or token should be printed by this test application.
const permissionConsumerSource = `package main
import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "net/http"
 "net/http/httptest"
 "os"
 "strings"
 "time"
 "github.com/jackc/pgx/v5/pgxpool"
 "golang.org/x/crypto/bcrypt"
 "%s/foundation/host"
 "%s/foundation/module"
 "%s/foundation/migrate"
 "%s/platform/audit"
 "%s/platform/authorization"
 "%s/platform/identity"
 "%s/platform/organization"
 "example.invalid/project/%s/internal/business"
)
const targetID="00000000-0000-4000-8000-000000000080"
func must(err error, stage string) { if err!=nil { panic(stage) } }
func main() {
 ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second); defer cancel()
 if len(os.Args)!=2 { panic("mode") }; mode:=os.Args[1]
 pool,err:=pgxpool.New(ctx,os.Getenv("SIM_TEST_DSN")); must(err,"pool"); defer pool.Close()
 project:=&business.Module{}
 plan,err:=authorization.NewPermissionPlan([]authorization.PermissionContribution{{Owner:project.Name(),Definitions:project.PermissionDefinitions()}}); must(err,"permission plan")
 if mode=="role-preview" {
  report,err:=authorization.PreviewPermissionUpgrade(ctx,pool,plan.Definitions()); must(err,"role preview")
  if report.RolesScanned<1 { panic("baseline role was not scanned") }
  if report.Compatible { fmt.Println("preview=compatible") } else {
   if len(report.Findings)!=1 || len(report.Findings[0].MissingPrerequisites)!=1 || report.Findings[0].MissingPrerequisites[0]!="role.audit" { panic("missing prerequisite not identified") }
   fmt.Println("preview=incompatible")
  }; return
 }
 if mode=="schema" {
  err:=authorization.Check(ctx,pool)
  if errors.Is(err,migrate.ErrHistoryMismatch) { fmt.Println("schema=not-ready") } else { must(err,"schema check"); fmt.Println("schema=ready") }; return
 }
 if mode=="migrate" { must(authorization.Migrate(ctx,pool),"authorization upgrade"); fmt.Println("migration=done"); return }
 if mode=="init" {
  must(identity.MigrateIdentity(ctx,pool),"identity migration")
  must(organization.Migrate(ctx,pool),"organization migration")
  must(authorization.Migrate(ctx,pool),"authorization migration")
  must(audit.Migrate(ctx,pool),"audit migration")
  _,err=pool.Exec(ctx,"CREATE SCHEMA app_data; CREATE TABLE app_data.marker (value text NOT NULL)"); must(err,"project schema")
  _,err=pool.Exec(ctx,"INSERT INTO app_data.marker(value) VALUES($1)",business.Name()); must(err,"project data")
  must(identity.BootstrapAdmin(ctx,pool,strings.NewReader("local-test-password-01")),"bootstrap")
 }
 runtime,err:=identity.New(pool,identity.Options{JWTKey:bytes.Repeat([]byte{'x'},32),Issuer:"test",Audience:"test",AccessLifetime:time.Minute,RefreshLifetime:time.Hour}); must(err,"identity")
 provider,err:=authorization.NewModule(pool,runtime,plan.Definitions()); must(err,"authorization module")
 modules:=[]module.Module{runtime.Module(),provider,project}
 must(plan.ValidateAssembly(provider,modules),"permission assembly")
 h,err:=host.NewStrict(modules...); must(err,"host")
 startErr:=h.Start(ctx)
 if mode=="hostcheck" {
  if errors.Is(startErr,migrate.ErrHistoryMismatch) { fmt.Println("host=not-ready") } else { must(startErr,"host check"); fmt.Println("host=ready"); must(h.Stop(context.Background()),"host stop") }; return
 }
 must(startErr,"start"); defer h.Stop(context.Background())
 request:=func(method,path,body,token string,status int) []byte {
  req:=httptest.NewRequest(method,path,strings.NewReader(body)); req.Header.Set("Content-Type","application/json"); req.Header.Set("X-Keel-Request","1")
  if token!="" { req.Header.Set("Authorization","Bearer "+token) }; w:=httptest.NewRecorder(); h.Handler().ServeHTTP(w,req); if w.Code!=status { panic("HTTP status") }; return w.Body.Bytes()
 }
 loginAs:=func(name,password string) (string,identity.Principal) {
  body,err:=json.Marshal(map[string]string{"login":name,"password":password}); must(err,"login body")
  var data struct{Access string ` + "`json:\"access_token\"`" + `}; must(json.Unmarshal(request(http.MethodPost,"/api/v1/auth/login",string(body),"",200),&data),"login response")
  p,err:=runtime.Authenticate(ctx,data.Access); must(err,"authenticate"); return data.Access,p
 }
 login:=func(password string) (string,identity.Principal) { return loginAs("admin",password) }
 roles:=provider.Service()
 if mode=="init" {
  token,_:=login("local-test-password-01")
  request(http.MethodPut,"/api/v1/auth/password",` + "`{\"current_password\":\"local-test-password-01\",\"new_password\":\"local-test-password-02\"}`" + `,token,204)
  _,p:=login("local-test-password-02")
  baseline,err:=roles.Create(ctx,p,authorization.RoleInput{Name:"baseline",Permissions:[]string{"role.read","role.old"},Scope:authorization.Scope{Kind:"all"}}); must(err,"baseline role")
  hash,err:=bcrypt.GenerateFromPassword([]byte("local-test-password-03"),bcrypt.DefaultCost); must(err,"target hash")
  _,err=pool.Exec(ctx,"INSERT INTO identity.accounts(id,login,password_hash) VALUES($1,'target',$2)",targetID,string(hash)); must(err,"target")
  _,err=roles.ReplaceAssignments(ctx,p,targetID,0,[]string{baseline.ID}); must(err,"baseline assignment")
  fmt.Println("initialized="+business.Name()); return
 }
 if mode=="role-check" {
  _,p:=loginAs("target","local-test-password-03")
  err:=provider.WithinResourceWrite(ctx,p,func(_ authorization.SQLTransaction,d *authorization.Decision) error {
   if err:=d.RequireGlobal(ctx,"role.old"); err!=nil { return err }; return d.RecordSuccess(ctx,"role.old","test","fixture")
  })
  if errors.Is(err,authorization.ErrRolePermissionState) { fmt.Println("role=stale") } else { must(err,"role check"); fmt.Println("role=valid") }; return
 }
 if mode=="role-repair" {
  _,p:=login("local-test-password-02"); page,err:=roles.List(ctx,p,authorization.RoleQuery{Search:"baseline",Limit:10}); must(err,"list role")
  if len(page.Roles)!=1 { panic("baseline missing") }; role:=page.Roles[0]
  _,err=roles.Revise(ctx,p,role.ID,role.Version,authorization.RoleInput{Name:role.Name,Permissions:[]string{"role.read","role.old"},Scope:authorization.Scope{Kind:"all"}}); must(err,"repair role"); fmt.Println("role=repaired"); return
 }
 if mode!="check" { panic("unknown mode") }
 must(authorization.Check(ctx,pool),"authorization readiness")
 var marker string; must(pool.QueryRow(ctx,"SELECT value FROM app_data.marker").Scan(&marker),"read project data"); if marker!=business.Name() { panic("project data changed") }
 _,p:=login("local-test-password-02")
 page,err:=roles.List(ctx,p,authorization.RoleQuery{Search:"baseline",Limit:10}); must(err,"read baseline")
 if len(page.Roles)!=1 { panic("baseline missing") }
 assigned,err:=roles.GetAssignments(ctx,p,targetID); must(err,"read assignment")
 if assigned.Version!=1 || len(assigned.RoleIDs)!=1 || assigned.RoleIDs[0]!=page.Roles[0].ID { panic("assignment changed") }
 role,err:=roles.Create(ctx,p,authorization.RoleInput{Name:"preview",Permissions:[]string{"role.preview"},Scope:authorization.Scope{Kind:"all"}})
 if errors.Is(err,authorization.ErrUnknownPermission) { fmt.Println("permission=unavailable") } else {
  must(err,"preview role"); if len(role.Permissions)!=2 || role.Permissions[0]!="role.preview" || role.Permissions[1]!="role.read" { panic("permission dependencies") }; fmt.Println("permission=available")
 }
 fmt.Println(marker)
}
`
