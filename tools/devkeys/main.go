// Command devkeys writes a local-only Ed25519 JWT keypair.
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"paylens/internal/platform/authjwt"
)

func main() {
	out := flag.String("out", "deploy/dev-keys", "output directory")
	flag.Parse()

	priv, pub, err := authjwt.GenerateKeyPair()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	// 0644: the distroless image runs as a non-root user and must read the
	// mounted file. Acceptable only because these keys are for local dev.
	for name, data := range map[string][]byte{"jwt_private.pem": priv, "jwt_public.pem": pub} {
		if err := os.WriteFile(filepath.Join(*out, name), data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	log.Printf("wrote keypair to %s", *out)
}
