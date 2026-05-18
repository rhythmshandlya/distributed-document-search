package opensearch

import (
	"crypto/tls"
	"net/http"

	"github.com/opensearch-project/opensearch-go/v3"
	"github.com/opensearch-project/opensearch-go/v3/opensearchapi"
)

// NewClient constructs an opensearchapi.Client (the v3 high-level client) configured
// for the provided addresses. TLS verification is skipped to support local/dev clusters
// that use self-signed certs; production deployments should layer a proper TLS config.
func NewClient(addresses []string) (*opensearchapi.Client, error) {
	return opensearchapi.NewClient(opensearchapi.Config{
		Client: opensearch.Config{
			Addresses: addresses,
			Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		},
	})
}
