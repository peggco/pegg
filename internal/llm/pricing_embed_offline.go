//go:build offline

package llm

import _ "embed"

//go:embed models-v2.json
var embeddedModelsJSON []byte

func embeddedModelsData() []byte {
	return embeddedModelsJSON
}
