package sops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"filippo.io/age"
	"github.com/dihedron/sidera/pkg/sdk"
	"github.com/getsops/sops/v3"
	"github.com/getsops/sops/v3/aes"
	sopsage "github.com/getsops/sops/v3/age"
	"github.com/getsops/sops/v3/cmd/sops/common"
	"github.com/getsops/sops/v3/cmd/sops/formats"
	"github.com/getsops/sops/v3/config"
	"github.com/getsops/sops/v3/logging"
	"github.com/sirupsen/logrus"
)

// settings are the plugin's, under plugins.sops in sidera.yaml.
type settings struct {
	AgeIdentity sdk.Secret `sidera:"age_identity,required" doc:"the age identities that open the files: the text of a keys.txt, with one AGE-SECRET-KEY-... per line"`
}

// source serves the backend sops.
type source struct {
	identities sopsage.ParsedIdentities
	mu         sync.Mutex
	files      map[string]sops.TreeBranch // decrypted, by path, for the run
}

func (s *source) configure(_ context.Context, in settings) error {
	ids, err := age.ParseIdentities(bytes.NewReader(in.AgeIdentity))
	if err != nil {
		// not err: it can quote the key
		return errors.New("age_identity holds no valid age identities: want one AGE-SECRET-KEY-... per line")
	}
	logging.SetLevel(logrus.PanicLevel) // the library's warnings can quote a file
	s.identities, s.files = ids, map[string]sops.TreeBranch{}
	return nil
}

func (*source) Backends() []string { return []string{"sops"} }

// Resolve gives the value at FILE#KEY.PATH; each file is decrypted once.
func (s *source) Resolve(_ context.Context, _, loc string) ([]byte, string, error) {
	file, keys, err := location(loc)
	if err != nil {
		return nil, "", err
	}
	if len(s.identities) == 0 {
		return nil, "", sdk.Errorf("invalid_argument", "the plugin has no settings: plugins.sops in sidera.yaml")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tree, ok := s.files[file]
	if !ok {
		if tree, err = s.decrypt(file); err != nil {
			return nil, "", err
		}
		s.files[file] = tree
	}
	v, ok := lookup(tree, keys)
	if !ok || v == nil {
		return nil, "", sdk.Errorf("not_found", "%s has no value at %q", file, loc[len(file)+1:])
	}
	if str, ok := v.(string); ok {
		return []byte(str), "", nil
	}
	b, err := json.Marshal(plain(v))
	if err != nil {
		return nil, "", sdk.Errorf("invalid_argument", "%s: the value at %q has no JSON form", file, loc[len(file)+1:])
	}
	return b, "", nil
}

// Release has nothing to do: a file gives no lease.
func (*source) Release(context.Context, []string) error { return nil }

// decrypt reads a file of the project, opens its data key with the
// configured identities only, and checks its MAC. The library's errors are
// not passed on: they can quote the file.
func (s *source) decrypt(file string) (sops.TreeBranch, error) {
	format := formats.FormatForPath(file)
	if format == formats.Binary {
		return nil, sdk.Errorf("invalid_argument", "%s: want a .yaml, .yml, .json, .env or .ini file", file)
	}
	data, err := read(file)
	if err != nil {
		return nil, err
	}
	tree, err := common.StoreForFormat(format, config.NewStoresConfig()).LoadEncryptedFile(data)
	if errors.Is(err, sops.MetadataNotFound) {
		return nil, sdk.Errorf("invalid_argument", "%s is not encrypted with sops", file)
	}
	if err != nil {
		return nil, sdk.Errorf("invalid_argument", "%s is not a valid SOPS file", file)
	}
	if len(tree.Branches) != 1 {
		return nil, sdk.Errorf("invalid_argument", "%s: want one document, not %d", file, len(tree.Branches))
	}
	if len(tree.Metadata.KeyGroups) > 1 {
		return nil, sdk.Errorf("invalid_argument", "%s: files with several key groups are not supported", file)
	}
	key := s.dataKey(tree.Metadata)
	if key == nil {
		return nil, sdk.Errorf("permission", "%s: no identity of age_identity opens it", file)
	}
	cipher := aes.NewCipher()
	mac, err := tree.Decrypt(key, cipher)
	if err != nil {
		return nil, sdk.Errorf("invalid_argument", "%s does not decrypt: it was changed without sops", file)
	}
	want, err := cipher.Decrypt(tree.Metadata.MessageAuthenticationCode, key, tree.Metadata.LastModified.Format(time.RFC3339))
	if err != nil || want != mac {
		return nil, sdk.Errorf("invalid_argument", "%s: its MAC does not match: it was changed without sops", file)
	}
	return tree.Branches[0], nil
}

// dataKey opens the file's data key, or gives nil. Recipients other than age's
// are skipped: they would make the plugin run gpg or call a cloud.
func (s *source) dataKey(m sops.Metadata) []byte {
	for _, group := range m.KeyGroups {
		for _, k := range group {
			if a, ok := k.(*sopsage.MasterKey); ok {
				s.identities.ApplyToMasterKey(a)
				if key, err := a.Decrypt(); err == nil {
					return key
				}
			}
		}
	}
	return nil
}

// read reads a file under the working directory, the project's root; os.Root
// refuses the symlinks that leave it.
func read(file string) ([]byte, error) {
	root, err := os.OpenRoot(".")
	if err != nil {
		return nil, fmt.Errorf("the project's root: %w", err)
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(filepath.FromSlash(file))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, sdk.Errorf("not_found", "%s: no such file in the project", file)
	case errors.Is(err, fs.ErrPermission):
		return nil, sdk.Errorf("permission", "%s: this user may not read it", file)
	case err != nil:
		return nil, sdk.Errorf("invalid_argument", "%s: %v", file, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, sdk.Errorf("invalid_argument", "%s: %v", file, err)
	}
	return data, nil
}

// location splits FILE#KEY.PATH; the keys are strings, and ints for [n].
func location(loc string) (string, []any, error) {
	bad := sdk.Errorf("invalid_argument", "want FILE#KEY.PATH, such as secrets/prod.yaml#db.users[0].password, with FILE in the project")
	file, path, ok := strings.Cut(loc, "#")
	if !ok || strings.Contains(path, "#") || strings.HasPrefix(file, "/") || !filepath.IsLocal(filepath.FromSlash(file)) {
		return "", nil, bad
	}
	var keys []any
	for _, part := range strings.Split(path, ".") {
		name, rest, indexed := strings.Cut(part, "[")
		if name == "" || strings.Contains(name, "]") {
			return "", nil, bad
		}
		keys = append(keys, name)
		if !indexed {
			continue
		}
		if !strings.HasSuffix(rest, "]") {
			return "", nil, bad
		}
		for _, n := range strings.Split(strings.TrimSuffix(rest, "]"), "][") {
			i, err := strconv.ParseUint(n, 10, 31)
			if err != nil {
				return "", nil, bad
			}
			keys = append(keys, int(i))
		}
	}
	return file, keys, nil
}

// lookup follows the keys down the tree.
func lookup(v any, keys []any) (any, bool) {
	for _, k := range keys {
		found := false
		switch x := v.(type) {
		case sops.TreeBranch:
			for _, item := range x {
				if item.Key == k { // a comment is a key of another type
					v, found = item.Value, true
					break
				}
			}
		case []any:
			items := uncommented(x)
			if i, ok := k.(int); ok && i < len(items) {
				v, found = items[i], true
			}
		}
		if !found {
			return nil, false
		}
	}
	return v, true
}

// uncommented drops the comments, which sops keeps among a list's items.
func uncommented(list []any) []any {
	items := []any{}
	for _, v := range list {
		if _, comment := v.(sops.Comment); !comment {
			items = append(items, v)
		}
	}
	return items
}

// plain turns a part of the tree into what encoding/json takes.
func plain(v any) any {
	switch x := v.(type) {
	case sops.TreeBranch:
		m := map[string]any{}
		for _, item := range x {
			if name, ok := item.Key.(string); ok { // not a comment
				m[name] = plain(item.Value)
			}
		}
		return m
	case []any:
		items := uncommented(x)
		for i := range items {
			items[i] = plain(items[i])
		}
		return items
	}
	return v
}
