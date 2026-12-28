package identity

import (
	"crypto/ed25519"
	"encoding/base64"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// NewTestService returns a Service with no database or Redis, good only for
// inspecting routes (used by the OpenAPI spec test).
func NewTestService() *Service {
	signer, _ := auth.NewSigner(base64.StdEncoding.EncodeToString(make([]byte, ed25519.SeedSize)))
	return &Service{signer: signer, verify: signer.Verifier()}
}
