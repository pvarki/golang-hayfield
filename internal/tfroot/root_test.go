package tfroot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviewRoot(t *testing.T) {
	dir := t.TempDir()
	fallback := `variable "EXTERNAL_JWT_PUBKEY_B64" {
  default = ""
}
variable "LETSENCRYPT_ENVIRONMENT" {
  default = "production"
}
`
	if err := os.WriteFile(filepath.Join(dir, "variables.tf"), []byte(fallback), 0600); err != nil {
		t.Fatal(err)
	}
	files := Files{
		"variables.tf": []byte("variable \"VM_SIZE\" {}\n"),
		"vm.tf":        []byte("create_option = \"Empty\"\n"),
		"vnet.tf":      []byte("location = azurerm_resource_group.cluster.location\n"),
		"providers.tf": []byte("use_oidc = true\n"),
	}
	for _, bad := range []string{"../vm.tf", "main.tf", "userdata.tf", "override.tf", "preview.tf", "evil_override.tf", ".terraform.lock.hcl"} {
		files[bad] = []byte("x")
		if files.Valid() {
			t.Fatal("accepted", bad)
		}
		delete(files, bad)
	}
	if err := files.Write(dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"vm.tf": "limsakone-preview", "vnet.tf": "data.azurerm_resource_group.cluster", "variables.tf": "EXTERNAL_JWT_PUBKEY_B64", "providers.tf": "use_oidc = false"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !strings.Contains(string(data), want) {
			t.Fatal(name, string(data), err)
		}
	}
}
