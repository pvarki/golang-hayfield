// Package enrollment isolates the first-admin trust root of each preview.
package enrollment

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"regexp"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azkeys"
)

const keyName = "limsakone-rmapi"

var versionID = regexp.MustCompile("^[0-9a-f]{32}$")
var invalid = errors.New("invalid enrollment key or response")

type Vault struct{ client *azkeys.Client }

func New(clientID string) (Vault, error) {
	if clientID == "" {
		return Vault{}, invalid
	}
	cred, err := azidentity.NewManagedIdentityCredential(&azidentity.ManagedIdentityCredentialOptions{ID: azidentity.ClientID(clientID)})
	if err != nil {
		return Vault{}, err
	}
	c, err := azkeys.NewClient("https://kv-limsakone-dev.vault.azure.net", cred, nil)
	return Vault{c}, err
}

// RMAPI consumes nonces locally. Never share a signing version across previews.
func (v Vault) Allocate(ctx context.Context) (string, string, error) {
	r, err := v.client.RotateKey(ctx, keyName, nil)
	if err != nil {
		return "", "", err
	}
	return publicKey(r.Key)
}

func publicKey(k *azkeys.JSONWebKey) (string, string, error) {
	if k == nil || k.KID == nil || !versionID.MatchString(k.KID.Version()) || k.Kty == nil || *k.Kty != azkeys.KeyTypeRSA || string(k.E) != "\x01\x00\x01" {
		return "", "", invalid
	}
	pub := rsa.PublicKey{N: new(big.Int).SetBytes(k.N), E: 65537}
	if pub.N.BitLen() != 3072 {
		return "", "", invalid
	}
	der, err := x509.MarshalPKIXPublicKey(&pub)
	if err != nil {
		return "", "", err
	}
	raw := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	return k.KID.Version(), base64.StdEncoding.EncodeToString(raw), nil
}

func (v Vault) Sign(ctx context.Context, version string, digest [sha256.Size]byte) ([]byte, error) {
	if !versionID.MatchString(version) {
		return nil, invalid
	}
	alg := azkeys.SignatureAlgorithmRS256
	r, err := v.client.Sign(ctx, keyName, version, azkeys.SignParameters{Algorithm: &alg, Value: digest[:]}, nil)
	if err != nil {
		return nil, err
	}
	if len(r.Result) != 384 {
		return nil, invalid
	}
	return r.Result, nil
}
