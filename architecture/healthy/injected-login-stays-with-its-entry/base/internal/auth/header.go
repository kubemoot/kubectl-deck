package auth

import (
	"net/http"

	"github.com/kubemoot/kubectl-deck/internal/credential"
)

type Header struct{ value credential.Secret }

func (h Header) Apply(to http.Header) { to.Set("Authorization", h.value.Reveal()) }
