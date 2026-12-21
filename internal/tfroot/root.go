// Package tfroot assembles the same preview configuration at image build and job startup.
package tfroot

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

type Files map[string][]byte

var ErrRoot = errors.New("incompatible Terraform preview files")
var filename = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*\.tf$`)

func allowed(name string) bool {
	switch name {
	case "main.tf", "outputs.tf", "userdata.tf", "preview.tf", "override.tf":
		return false
	}
	return filename.MatchString(name) && !strings.HasSuffix(name, "_override.tf")
}

// Read only regular top-level Terraform files. Never unpack the repository.
func Read(r io.Reader) (Files, error) {
	archive := &io.LimitedReader{R: r, N: 32 << 20}
	tr := tar.NewReader(archive)
	remaining := int64(256 << 10)
	files := Files{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		prefix, name, ok := strings.Cut(h.Name, "/")
		if prefix == "" || prefix == ".." || prefix == "." {
			return nil, ErrRoot
		}
		if !ok || strings.Contains(name, "/") || !strings.HasSuffix(name, ".tf") {
			continue
		}
		switch name {
		case "main.tf", "outputs.tf", "userdata.tf":
			continue
		}
		remaining -= h.Size + int64(len(name))
		if !allowed(name) || h.Typeflag != tar.TypeReg || remaining < 0 || files[name] != nil {
			return nil, ErrRoot
		}
		files[name], err = io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
	}
	if archive.N == 0 || !files.Valid() {
		return nil, ErrRoot
	}
	return files, nil
}

func (f Files) Valid() bool {
	for _, name := range []string{"providers.tf", "variables.tf", "vm.tf", "vnet.tf"} {
		if len(f[name]) == 0 {
			return false
		}
	}
	size := 0
	for name, data := range f {
		if !allowed(name) {
			return false
		}
		size += len(name) + len(data)
	}
	return size <= 256<<10
}

func (f Files) Digest() string {
	if len(f) == 0 {
		return ""
	}
	data, _ := json.Marshal(f)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

var oidc = regexp.MustCompile(`use_oidc[ \t]*= true`)
var disk = regexp.MustCompile(`(?m)^.*create_option[ \t]*= "Empty".*$`)

func (f Files) Write(dir string) error {
	if !f.Valid() {
		return ErrRoot
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if _, ok := f["talos.tf"]; ok {
		if err := root.Rename("talos.lock.hcl", ".terraform.lock.hcl"); err != nil {
			return err
		}
	}
	// The preview bootstrap needs these inputs even on branches predating them.
	fallback, err := root.ReadFile("variables.tf")
	if err != nil {
		return err
	}
	for name, data := range f {
		s := string(data)
		if name == "variables.tf" {
			for _, variable := range []string{"EXTERNAL_JWT_PUBKEY_B64", "LETSENCRYPT_ENVIRONMENT"} {
				start := `variable "` + variable + `"`
				if strings.Contains(s, start) {
					continue
				}
				_, rest, ok := strings.Cut(string(fallback), start)
				block, _, end := strings.Cut(rest, "\n}")
				if !ok || !end {
					return ErrRoot
				}
				s += "\n" + start + block + "\n}\n"
			}
		}
		s = strings.ReplaceAll(s, "azurerm_resource_group.cluster", "data.azurerm_resource_group.cluster")
		s = strings.ReplaceAll(s, `resource_provider_registrations = "legacy"`, `resource_provider_registrations = "none"`)
		s = oidc.ReplaceAllString(s, "use_oidc = false")
		s = strings.ReplaceAll(s, `"fi.fdf.pilvi.expires" : local.expires`, `"limsakone-preview" = "true"
    "fi.fdf.pilvi.expires" : local.expires`)
		s = disk.ReplaceAllString(s, `$0
  tags = { "fi.fdf.pilvi.expires" = local.expires, "limsakone-preview" = "true" }`)
		if err := root.WriteFile(name, []byte(s), 0600); err != nil {
			return err
		}
	}
	return nil
}
