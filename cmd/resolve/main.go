// Command resolve checks a build without access to Azure or PostgreSQL.
package main

import (
	"context"
	"fmt"
	"github.com/pvarki/golang-limsakone/internal/source"
	"log"
	"net/http"
	"os"
	"time"
)

func main() {
	input := "main"
	if len(os.Args) > 1 {
		input = os.Args[1]
	}
	c, e := source.New()
	if token := os.Getenv("GH_TOKEN"); token != "" {
		c = &source.Client{HTTP: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, Token: func(context.Context) (string, error) { return token, nil }}
	} else if e != nil {
		log.Fatal(e)
	}
	b, e := c.Resolve(context.Background(), input)
	if e != nil {
		log.Fatal(e)
	}
	if b.TIP {
		fmt.Printf("%s %s TIP connected %s\n", b.Source, b.SHA, b.Digest)
		return
	}
	fmt.Printf("%s %s %s %s run %d\n", b.Source, b.SHA, b.Version, b.Digest, b.RunID)
}
