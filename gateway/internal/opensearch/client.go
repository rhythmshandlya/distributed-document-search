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

// NewRepoWithURL builds a Repo configured with both the v3 typed client (for
// EnsureIndex/Upsert/Get/Delete) and a raw URL used by Search to bypass v3's
// quirky typed-Source decoding by reading the raw _search response directly.
func NewRepoWithURL(baseURL, index string) (*Repo, error) {
	c, err := NewClient([]string{baseURL})
	if err != nil {
		return nil, err
	}
	return &Repo{c: c, index: index, baseURL: baseURL, httpc: &http.Client{}}, nil
}
