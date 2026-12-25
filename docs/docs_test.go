// Package docs holds the tests that keep the sidera-sops-plugin Manual
// complete (sidera's .specs/sidera-docs.md §4): the manual is AsciiDoc in
// this directory, set as a PDF by aldvs through build.sh.
package docs

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/dihedron/sidera-sops-plugin/internal/sops"
	pluginv1 "github.com/dihedron/sidera/pkg/plugin/v1"
	"github.com/dihedron/sidera/pkg/sdk"
)

var update = flag.Bool("update", false, "rewrite the generated parts of the manual")

const referenceFile = "manual/generated/settings.adoc"

// read is the text of a file, with LF line ends: a Windows checkout may turn
// them into CRLF.
func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// chapters is the text of the files that match the pattern.
func chapters(t *testing.T, pattern string) string {
	t.Helper()
	files, err := filepath.Glob(pattern)
	if err != nil || len(files) == 0 {
		t.Fatalf("nothing matches %s: %v", pattern, err)
	}
	var b strings.Builder
	for _, f := range files {
		b.WriteString(read(t, f) + "\n")
	}
	return b.String()
}

// named fails for each name that the text does not hold in backquotes.
func named(t *testing.T, text, where string, names []string) {
	t.Helper()
	if len(names) == 0 {
		t.Fatalf("nothing to look for in %s", where)
	}
	for _, n := range names {
		if !strings.Contains(text, "`"+n+"`") {
			t.Errorf("%s does not name `%s`", where, n)
		}
	}
}

// manifest is the plugin's manifest, as sidera reads it.
func manifest(t *testing.T) *pluginv1.Manifest {
	t.Helper()
	conn, stop, err := sdk.InProcess(sops.Plugin(), pluginv1.UnimplementedExecutorServer{}, pluginv1.UnimplementedEventsServer{})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	m, err := pluginv1.NewProviderClient(conn).GetManifest(context.Background(), &pluginv1.GetManifestRequest{})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// spell is a type as sidera's operation show writes it.
func spell(ty *pluginv1.Type) string {
	kind := strings.ToLower(strings.TrimPrefix(ty.GetKind().String(), "KIND_"))
	switch kind {
	case "list", "optional":
		return kind + "[" + spell(ty.GetElem()) + "]"
	case "map":
		return "map[string, " + spell(ty.GetElem()) + "]"
	case "enum":
		return "enum{" + strings.Join(ty.GetValues(), ", ") + "}"
	case "record":
		fs := make([]string, len(ty.GetRecord().GetFields()))
		for i, f := range ty.GetRecord().GetFields() {
			fs[i] = f.GetName() + ": " + spell(f.GetType())
		}
		return "record{" + strings.Join(fs, ", ") + "}"
	}
	return kind
}

// value is a default as Starlark writes it.
func value(v *pluginv1.Value) string {
	switch x := v.GetKind().(type) {
	case *pluginv1.Value_Bool:
		if x.Bool {
			return "True"
		}
		return "False"
	case *pluginv1.Value_Int:
		return strconv.FormatInt(x.Int, 10)
	case *pluginv1.Value_Float:
		return strconv.FormatFloat(x.Float, 'g', -1, 64)
	case *pluginv1.Value_String_:
		return strconv.Quote(x.String_)
	case *pluginv1.Value_List:
		items := make([]string, len(x.List.GetItems()))
		for i, it := range x.List.GetItems() {
			items[i] = value(it)
		}
		return "[" + strings.Join(items, ", ") + "]"
	case *pluginv1.Value_Map:
		keys := slices.Sorted(func(yield func(string) bool) {
			for k := range x.Map.GetFields() {
				if !yield(k) {
					return
				}
			}
		})
		items := make([]string, len(keys))
		for i, k := range keys {
			items[i] = strconv.Quote(k) + ": " + value(x.Map.GetFields()[k])
		}
		return "{" + strings.Join(items, ", ") + "}"
	}
	return "None"
}

// cell is text for a table cell: a bar ends a cell, and a URL there is an
// example, not a link.
func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "https://", "\\https://")
}

// table writes the fields of a schema; an input that may be left out, with
// no default, is optional[...], as sidera makes it.
func table(t *testing.T, b *strings.Builder, title, where string, s *pluginv1.Schema, input bool) {
	if len(s.GetFields()) == 0 {
		return
	}
	fmt.Fprintf(b, "\n.%s\n[cols=\"1,3\"]\n|===\n| Name | Type and meaning\n", title)
	for _, f := range s.GetFields() {
		if strings.TrimSpace(f.GetDoc()) == "" {
			t.Errorf("%s: %s has no doc", where, f.GetName())
		}
		ty := spell(f.GetType())
		if input && !f.GetRequired() && f.GetDefault() == nil && f.GetType().GetKind() != pluginv1.Kind_KIND_OPTIONAL {
			ty = "optional[" + ty + "]"
		}
		var notes []string
		if input && f.GetRequired() {
			notes = append(notes, "required")
		}
		if f.GetDefault() != nil {
			notes = append(notes, "default "+value(f.GetDefault()))
		}
		if f.GetKnownAfterApply() {
			notes = append(notes, "known after apply")
		}
		doc := f.GetDoc()
		if len(notes) > 0 {
			doc += " (" + strings.Join(notes, ", ") + ")"
		}
		fmt.Fprintf(b, "\n| `%s`\n| `%s` +\n%s\n", f.GetName(), cell(ty), cell(doc))
	}
	b.WriteString("|===\n")
}

// The reference is what the manifest says today: a setting or its doc
// changed fails this test until "go test ./docs -update" writes the
// reference again, and every setting has a doc.
func TestSettingsReference(t *testing.T) {
	m := manifest(t)
	if len(m.GetConfig().GetFields()) < 1 || !slices.Equal(m.GetSecretBackends(), []string{"sops"}) {
		t.Fatalf("manifest: %d settings, backends %v", len(m.GetConfig().GetFields()), m.GetSecretBackends())
	}
	var b strings.Builder
	b.WriteString("// Generated by \"go test ./docs -update\" from the plugin's manifest: do not edit.\n")
	b.WriteString("\n=== Settings of the plugin\n\nUnder `plugins.sops` in `sidera.yaml`.\n")
	table(t, &b, "Settings", "plugins.sops", m.GetConfig(), true)
	for _, f := range m.GetConfig().GetFields() {
		if r := f.GetType().GetRecord(); r != nil {
			table(t, &b, "Settings of "+f.GetName(), "plugins.sops."+f.GetName(), r, true)
		}
	}
	got := b.String()
	if *update {
		if err := os.WriteFile(filepath.FromSlash(referenceFile), []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if want := read(t, referenceFile); got != want {
		t.Errorf("%s is stale: run go test ./docs -update", referenceFile)
	}
	if !strings.Contains(chapters(t, "manual/23-*.adoc"), "include::generated/settings.adoc[]") {
		t.Errorf("the reference chapter does not include %s", referenceFile)
	}
}

// Every kind of error the plugin raises is named in the chapter on errors.
func TestErrorKindsNamed(t *testing.T) {
	files, err := filepath.Glob("../internal/sops/*.go")
	if err != nil {
		t.Fatal(err)
	}
	kind := regexp.MustCompile(`sdk\.Errorf\("([a-z_]+)"`)
	var kinds []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		for _, m := range kind.FindAllStringSubmatch(read(t, f), -1) {
			kinds = append(kinds, m[1])
		}
	}
	slices.Sort(kinds)
	named(t, chapters(t, "manual/22-*.adoc"), "the errors chapter", slices.Compact(kinds))
}

// Every path of the code that Part III names exists, so that a file or a
// package renamed fails here.
func TestCodePathsExist(t *testing.T) {
	path := regexp.MustCompile("`((?:cmd|internal|pkg)/[A-Za-z0-9_./-]+)`")
	found := 0
	for _, m := range path.FindAllStringSubmatch(chapters(t, "manual/3*.adoc"), -1) {
		found++
		if _, err := os.Stat(filepath.FromSlash("../" + m[1])); err != nil {
			t.Errorf("Part III names %s, which does not exist", m[1])
		}
	}
	if found == 0 {
		t.Error("Part III names no path of the code")
	}
}
