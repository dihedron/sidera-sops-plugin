package sops

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/dihedron/sidera/pkg/sdk"
	"github.com/dihedron/sidera/pkg/sdk/sdktest"
	"github.com/getsops/sops/v3"
	"github.com/getsops/sops/v3/aes"
	sopsage "github.com/getsops/sops/v3/age"
	"github.com/getsops/sops/v3/cmd/sops/common"
	"github.com/getsops/sops/v3/cmd/sops/formats"
	"github.com/getsops/sops/v3/config"
	"github.com/getsops/sops/v3/pgp"
)

const yamlText = `# a comment
db:
  password: yaml-db-password
  port: 5432
  tls: true
  nothing: null
  empty: ""
  users:
    # the first user
    - name: alice
      password: alice-password
    - name: bob
      tags: [a, b]
  matrix: [[1, 2], [3, 4]]
`

func identity(t *testing.T) *age.HybridIdentity {
	t.Helper()
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// encrypt writes text as sops does, for the groups of recipients.
func encrypt(t *testing.T, path, text string, groups ...sops.KeyGroup) {
	t.Helper()
	store := common.StoreForFormat(formats.FormatForPath(path), config.NewStoresConfig())
	branches, err := store.LoadPlainFile([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	tree := sops.Tree{Branches: branches, Metadata: sops.Metadata{KeyGroups: groups, Version: "3.13.3", LastModified: time.Now().UTC(), ShamirThreshold: len(groups)}}
	key := []byte("0123456789abcdef0123456789abcdef")
	for _, g := range groups {
		for _, k := range g {
			if a, ok := k.(*sopsage.MasterKey); ok {
				if err := a.Encrypt(key); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if err := common.EncryptTree(common.EncryptTreeOpts{DataKey: key, Tree: &tree, Cipher: aes.NewCipher()}); err != nil {
		t.Fatal(err)
	}
	out, err := store.EmitEncryptedFile(tree)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, string(out))
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func to(t *testing.T, id *age.HybridIdentity) sops.KeyGroup {
	t.Helper()
	return recipient(t, id.Recipient().String())
}

func recipient(t *testing.T, r string) sops.KeyGroup {
	t.Helper()
	k, err := sopsage.MasterKeyFromRecipient(r)
	if err != nil {
		t.Fatal(err)
	}
	return sops.KeyGroup{k}
}

// project is a project with files for id, as the working directory: sidera
// starts a plugin in the project's root.
func project(t *testing.T) (string, *age.HybridIdentity) {
	t.Helper()
	root, id := t.TempDir(), identity(t)
	t.Chdir(root)
	t.Setenv("SOPS_TEST_AGE", "# created: today\n"+id.String()+"\n")
	write(t, "sidera.yaml", "plugins:\n  sops:\n    age_identity: env:SOPS_TEST_AGE\n")
	return root, id
}

func TestSecretSource(t *testing.T) {
	root, id := project(t)
	classic, err := age.GenerateX25519Identity() //nolint:staticcheck // the kind most people have: it must open files too
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOPS_TEST_AGE", os.Getenv("SOPS_TEST_AGE")+classic.String()+"\n")
	encrypt(t, "classic.yaml", yamlText, recipient(t, classic.Recipient().String()))
	encrypt(t, "secrets/prod.yaml", yamlText, to(t, id))
	encrypt(t, "app.json", `{"api": {"token": "json-api-token", "n": 1.5}, "list": ["first-item", "second-item"]}`, to(t, id))
	encrypt(t, "app.env", "API_KEY=dotenv-api-key\n", to(t, id))
	encrypt(t, "app.ini", "[db]\npassword = ini-db-password\n", to(t, id))
	encrypt(t, "theirs.yaml", yamlText, to(t, identity(t)))
	encrypt(t, "both.yaml", yamlText, append(append(sops.KeyGroup{pgp.NewMasterKeyFromFingerprint("85D77543B3D624B63CEA9E6DBC17301B491B3F21")}, to(t, identity(t))...), to(t, id)...))
	encrypt(t, "shamir.yaml", yamlText, to(t, id), to(t, id))
	encrypt(t, "docs.yaml", "a: first-document\n---\na: second-document\n", to(t, id))
	write(t, "plain.yaml", "db:\n  password: never-encrypted\n")
	write(t, "broken.yaml", "db: [never-closed\n")
	b, err := os.ReadFile("secrets/prod.yaml")
	if err != nil {
		t.Fatal(err)
	}
	enc := string(b)
	// a key renamed, and a value taken out: the first fails to decrypt, the
	// second only fails the MAC
	write(t, "renamed.yaml", strings.Replace(enc, "password:", "passw0rd:", 1))
	var kept []string
	for _, l := range strings.Split(enc, "\n") {
		if !strings.Contains(l, "port:") {
			kept = append(kept, l)
		}
	}
	write(t, "removed.yaml", strings.Join(kept, "\n"))
	write(t, "secrets/prod.txt", enc)

	cases := []sdktest.SecretCase{
		{Ref: "sops:secrets/prod.yaml#db.password", Want: "yaml-db-password"},
		{Ref: "sops:secrets/prod.yaml#db.port", Want: "5432"},
		{Ref: "sops:secrets/prod.yaml#db.tls", Want: "true"},
		{Ref: "sops:secrets/prod.yaml#db.users[0].password", Want: "alice-password"},
		{Ref: "sops:secrets/prod.yaml#db.users[1]", Want: `{"name":"bob","tags":["a","b"]}`},
		{Ref: "sops:secrets/prod.yaml#db.matrix[1][0]", Want: "3"},
		{Ref: "sops:app.json#api.token", Want: "json-api-token"},
		{Ref: "sops:app.json#api.n", Want: "1.5"},
		{Ref: "sops:app.json#list[1]", Want: "second-item"},
		{Ref: "sops:app.env#API_KEY", Want: "dotenv-api-key"},
		{Ref: "sops:app.ini#db.password", Want: "ini-db-password"},
		{Ref: "sops:both.yaml#db.password", Want: "yaml-db-password"},
		{Ref: "sops:classic.yaml#db.password", Want: "yaml-db-password"},

		{Ref: "sops:secrets/prod.yaml#db.nope", WantErr: `not_found: secrets/prod.yaml has no value at "db.nope"`},
		{Ref: "sops:secrets/prod.yaml#db.nothing", WantErr: "not_found"},
		{Ref: "sops:secrets/prod.yaml#db.users[2]", WantErr: "not_found"},
		{Ref: "sops:secrets/prod.yaml#db[0]", WantErr: "not_found"},
		{Ref: "sops:secrets/prod.yaml#db.password.x", WantErr: "not_found"},
		{Ref: "sops:nope.yaml#a", WantErr: "not_found: nope.yaml: no such file"},
		{Ref: "sops:theirs.yaml#db.password", WantErr: "permission: theirs.yaml: no identity"},
		{Ref: "sops:renamed.yaml#db.port", WantErr: "invalid_argument: renamed.yaml does not decrypt"},
		{Ref: "sops:removed.yaml#db.password", WantErr: "invalid_argument: removed.yaml: its MAC does not match"},
		{Ref: "sops:shamir.yaml#db.password", WantErr: "several key groups"},
		{Ref: "sops:docs.yaml#a", WantErr: "want one document, not 2"},
		{Ref: "sops:plain.yaml#db.password", WantErr: "plain.yaml is not encrypted with sops"},
		{Ref: "sops:broken.yaml#db", WantErr: "broken.yaml is not a valid SOPS file"},
		{Ref: "sops:secrets/prod.txt#db.password", WantErr: "want a .yaml"},
		{Ref: "sops:../prod.yaml#a", WantErr: "invalid_argument"},
		{Ref: "sops:/etc/prod.yaml#a", WantErr: "invalid_argument"},
	}
	if runtime.GOOS != "windows" { // where a symlink needs a privilege
		out := filepath.Join(t.TempDir(), "outside.yaml")
		write(t, out, enc)
		for link, target := range map[string]string{"out.yaml": out, "in.yaml": "secrets/prod.yaml"} {
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
		}
		cases = append(cases,
			sdktest.SecretCase{Ref: "sops:out.yaml#db.password", WantErr: "invalid_argument"},
			sdktest.SecretCase{Ref: "sops:in.yaml#db.password", Want: "yaml-db-password"})
	}
	sdktest.SecretSource(t, Plugin(), root, cases)
}

// An empty string is a value; a file is read once per run, and one that
// failed is read again.
func TestOncePerRun(t *testing.T) {
	_, id := project(t)
	s := &source{}
	if err := s.configure(t.Context(), settings{AgeIdentity: sdk.Secret(id.String())}); err != nil {
		t.Fatal(err)
	}
	get := func(loc string) (string, error) {
		v, lease, err := s.Resolve(t.Context(), "sops", loc)
		if lease != "" {
			t.Errorf("%s: a lease", loc)
		}
		return string(v), err
	}
	if _, err := get("a.yaml#db.port"); kind(err) != "not_found" {
		t.Fatalf("no file: %v", err)
	}
	encrypt(t, "a.yaml", yamlText, to(t, id))
	if v, err := get("a.yaml#db.empty"); err != nil || v != "" {
		t.Errorf("empty: %q, %v", v, err)
	}
	if err := os.Remove("a.yaml"); err != nil {
		t.Fatal(err)
	}
	if v, err := get("a.yaml#db.port"); err != nil || v != "5432" {
		t.Errorf("after the file is gone: %q, %v", v, err)
	}
	if err := s.Release(t.Context(), []string{"x"}); err != nil {
		t.Error(err)
	}
}

// The identities come from the settings alone, and an error never quotes one.
func TestIdentities(t *testing.T) {
	_, id := project(t)
	encrypt(t, "a.yaml", yamlText, to(t, id))
	t.Setenv("SOPS_AGE_KEY", id.String())
	s := &source{}
	if _, _, err := s.Resolve(t.Context(), "sops", "a.yaml#db.port"); kind(err) != "invalid_argument" {
		t.Errorf("no settings: %v", err)
	}
	if err := s.configure(t.Context(), settings{AgeIdentity: sdk.Secret(identity(t).String())}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Resolve(t.Context(), "sops", "a.yaml#db.port"); kind(err) != "permission" {
		t.Errorf("the environment gave a key: %v", err)
	}
	for _, bad := range []string{"", "# nothing\n", "AGE-SECRET-KEY-1TYPO", "AGE-PLUGIN-YUBIKEY-1QQQQ", id.Recipient().String()} {
		err := s.configure(t.Context(), settings{AgeIdentity: sdk.Secret(bad)})
		if err == nil || !strings.Contains(err.Error(), "age_identity holds no valid") || strings.Contains(err.Error(), "TYPO") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func kind(err error) string {
	var e *sdk.Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return ""
}

func TestLocation(t *testing.T) {
	for in, want := range map[string][]any{
		"a.yaml#b":              {"b"},
		"d/a.yaml#b.c[0][12]":   {"b", "c", 0, 12},
		"a.yaml#b[1].c":         {"b", 1, "c"},
		"a.yaml#api key":        {"api key"},
		"a.yaml":                nil,
		"a.yaml#":               nil,
		"#b":                    nil,
		"a.yaml#b#c":            nil,
		"a.yaml#b..c":           nil,
		"a.yaml#[0]":            nil,
		"a.yaml#b[":             nil,
		"a.yaml#b[]":            nil,
		"a.yaml#b[-1]":          nil,
		"a.yaml#b[0]c":          nil,
		"a.yaml#b]":             nil,
		"a.yaml#b[99999999999]": nil,
		"/a.yaml#b":             nil,
		"../a.yaml#b":           nil,
		"d/../../a.yaml#b":      nil,
	} {
		_, keys, err := location(in)
		if want == nil {
			if kind(err) != "invalid_argument" {
				t.Errorf("%q: %v, %v; want invalid_argument", in, keys, err)
			}
			continue
		}
		if err != nil || len(keys) != len(want) {
			t.Errorf("%q: %v, %v; want %v", in, keys, err, want)
			continue
		}
		for i := range want {
			if keys[i] != want[i] {
				t.Errorf("%q: %v, want %v", in, keys, want)
			}
		}
	}
}

func FuzzLocation(f *testing.F) {
	for _, s := range []string{"a.yaml#b.c[0][1].d", "../a#b", "/a#b", "a#b#c", "a#[0]", "a#b[", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		file, keys, err := location(s)
		if err != nil {
			return
		}
		if !strings.HasPrefix(s, file+"#") || !filepath.IsLocal(file) || len(keys) == 0 {
			t.Fatalf("%q accepted as %q, %v", s, file, keys)
		}
		for i, k := range keys {
			switch k := k.(type) {
			case string:
				if k == "" || strings.ContainsAny(k, ".#[]") {
					t.Fatalf("%q accepted with the key %q", s, k)
				}
			case int:
				if i == 0 || k < 0 {
					t.Fatalf("%q accepted with the index %d at %d", s, k, i)
				}
			}
		}
	})
}
