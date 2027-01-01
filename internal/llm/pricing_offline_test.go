//go:build offline

package llm

import (
	"context"
	"testing"
)

func TestOfflineEmbeddedModels(t *testing.T) {
	data := embeddedModelsData()
	if len(data) == 0 {
		t.Fatal("offline build must embed models-v2.json")
	}
	t.Setenv("PEGG_MODELS_DATA_URL", "http://127.0.0.1:9/unreachable.json")
	prices, err := FetchPrices(context.Background())
	if err != nil {
		t.Fatalf("FetchPrices: %v", err)
	}
	if len(prices) == 0 {
		t.Fatal("embedded models decoded to an empty catalog")
	}
}
