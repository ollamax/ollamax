package pluginmarket

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// DefaultMarketplaceDataset is the public ModelScope dataset that hosts the
// Ollamax plugin marketplace (index.json + packages/*.7z). Anyone can read it
// anonymously; publishing only needs a ModelScope account.
const DefaultMarketplaceDataset = "jfjijiogkijijg/ollamax-plugins"

// DefaultMarketplaceURL is the built-in marketplace index URL, resolved from
// the dataset's master branch.
const DefaultMarketplaceURL = "https://www.modelscope.cn/datasets/" + DefaultMarketplaceDataset + "/resolve/master/index.json"

// DefaultMarketplaceHTTPTimeout bounds catalog/index requests.
const DefaultMarketplaceHTTPTimeout = 30 * time.Second

// FetchIndex downloads and validates a marketplace index from sourceURL.
// The index must be served over https and is size-limited to MaxIndexBytes.
func FetchIndex(ctx context.Context, client *http.Client, sourceURL string) (MarketIndex, error) {
	if !httpsURL(sourceURL) {
		return MarketIndex{}, fmt.Errorf("market index URL must use https://")
	}
	if client == nil {
		client = &http.Client{Timeout: DefaultMarketplaceHTTPTimeout}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return MarketIndex{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ollamax-plugin-market")
	resp, err := client.Do(req)
	if err != nil {
		return MarketIndex{}, fmt.Errorf("fetch market index: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return MarketIndex{}, fmt.Errorf("fetch market index: unexpected HTTP status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxIndexBytes+1))
	if err != nil {
		return MarketIndex{}, fmt.Errorf("read market index: %w", err)
	}
	if len(body) > MaxIndexBytes {
		return MarketIndex{}, fmt.Errorf("market index exceeds %d bytes", MaxIndexBytes)
	}
	return ParseIndex(body, sourceURL)
}
