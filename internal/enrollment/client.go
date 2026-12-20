package enrollment

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"os"
	"time"
)

// PreviewClient confines staging trust to requests for a staging preview.
func PreviewClient(staging bool, timeout time.Duration) (*http.Client, error) {
	c := &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if staging {
		pem, err := os.ReadFile("/etc/limsakone/staging.pem")
		if err != nil {
			return nil, err
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid Let's Encrypt staging roots")
		}
		c.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DisableKeepAlives: true}
	}
	return c, nil
}
