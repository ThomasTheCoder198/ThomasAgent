package util

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

// EncodeJSONL writes one compact JSON object per line, LF-terminated, UTF-8 without BOM. HTML escaping is off so a
// question containing < or & stays readable by the owner who edits the file.
func EncodeJSONL(lines []model.ExportLine) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	for _, line := range lines {
		if err := encoder.Encode(line); err != nil {
			return nil, fmt.Errorf("eval: encode candidate %s: %w", line.ID, err)
		}
	}
	return buffer.Bytes(), nil
}
