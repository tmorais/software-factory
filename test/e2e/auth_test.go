package e2e

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"

	"github.com/tmorais/software-factory/internal/api"
)

var ownerToken = strings.Repeat("a", 64)

var ownerAuth = api.DecisionAuth{OwnerSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(ownerToken)))}

func asOwner(req *http.Request) *http.Request {
	req.Header.Set("Authorization", "Bearer "+ownerToken)
	return req
}
