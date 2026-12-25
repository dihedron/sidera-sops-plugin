//go:build lab

package sops

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestLab runs sidera itself, as an operator does: a file encrypted by the
// sops program, the plugin installed in a project, and a course whose request
// bodies are sops: secrets. Each body reaches the server, and no value is in
// the output or the logbook.
func TestLab(t *testing.T) {
	bin := t.TempDir()
	run := func(env []string, name string, args ...string) string {
		t.Helper()
		c := exec.Command(name, args...)
		c.Env = append(os.Environ(), env...)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	run(nil, "go", "build", "-o", filepath.Join(bin, "sidera"), "github.com/dihedron/sidera/cmd/sidera")
	run(nil, "go", "build", "-o", filepath.Join(bin, "sidera-sops"), "../../cmd/sidera-sops")
	run([]string{"GOBIN=" + bin}, "go", "install", "github.com/getsops/sops/v3/cmd/sops@v3.13.3")

	_, id := project(t)
	write(t, "secrets.yaml", yamlText)
	run(nil, filepath.Join(bin, "sops"), "encrypt", "--age", id.Recipient().String(), "--in-place", "secrets.yaml")
	if b, err := os.ReadFile("secrets.yaml"); err != nil || strings.Contains(string(b), "yaml-db-password") {
		t.Fatalf("not encrypted: %v", err)
	}

	var bodies []string // one task: no two requests at once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		sum := sha256.Sum256(body)
		_, _ = io.WriteString(w, hex.EncodeToString(sum[:]))
	}))
	defer srv.Close()
	write(t, "site.star", `load("@op//http", "http")
def main(ctx):
    send = lambda ref: http.request(url = "`+srv.URL+`", secret_body = secret(ref)).out.body
    return [send("sops:secrets.yaml#db.password"), send("sops:secrets.yaml#db.users[0].password")]
`)
	env := []string{"XDG_DATA_HOME=" + t.TempDir()}
	sidera := filepath.Join(bin, "sidera")
	run(env, sidera, "plugin", "install", "sops@0.0.0", filepath.Join(bin, "sidera-sops"))
	run(env, sidera, "course", "preflight", "site.star")
	out := run(env, sidera, "course", "apply", "site.star", "-o", "plain", "--dir", "runs")
	srv.Close() // waits for the handlers

	want := []string{"yaml-db-password", "alice-password"}
	if strings.Join(bodies, " ") != strings.Join(want, " ") {
		t.Fatalf("the server got %d bodies, not the %d values", len(bodies), len(want))
	}
	for _, v := range append(want, id.String()) {
		if strings.Contains(out, v) {
			t.Error("the output holds a value")
		}
		err := filepath.WalkDir("runs", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			if strings.Contains(string(data), v) {
				t.Errorf("%s holds a value", p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
