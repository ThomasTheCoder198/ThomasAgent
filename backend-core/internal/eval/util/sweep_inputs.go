package util

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

const (
	thresholdSeparator = ","
	minThresholdValue  = 0.0
	maxThresholdValue  = 1.0
	maxPairLineBytes   = 1 << 20
	floatBits          = 64
)

// ParseThresholds reads `--thresholds 0.5,0.55,...`. The list comes from the coordinator; there is no default, so
// a sweep never runs on a grid nobody chose. Every value is a probability.
func ParseThresholds(raw string) ([]float64, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("eval: --thresholds is empty")
	}
	var thresholds []float64
	for _, entry := range strings.Split(raw, thresholdSeparator) {
		value, err := strconv.ParseFloat(strings.TrimSpace(entry), floatBits)
		if err != nil || math.IsNaN(value) || value < minThresholdValue || value > maxThresholdValue {
			return nil, fmt.Errorf("eval: threshold %q is not a number in [%v, %v]", entry, minThresholdValue, maxThresholdValue)
		}
		thresholds = append(thresholds, value)
	}
	return thresholds, nil
}

// ReadPairs reads the (claim, evidence) pairs of the citation sweep: JSONL, one `{"claim", "evidence"}` per line.
// The e2e report is content-free, so the pairs come from a file the coordinator produced from real answers.
func ReadPairs(path string) ([]model.Pair, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("eval: read pairs: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(nil, maxPairLineBytes)
	var pairs []model.Pair
	for number := 1; scanner.Scan(); number++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var entry struct {
			Claim    string `json:"claim"`
			Evidence string `json:"evidence"`
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			return nil, fmt.Errorf("eval: pairs line %d: invalid JSON: %w", number, err)
		}
		if entry.Claim == "" || entry.Evidence == "" {
			return nil, fmt.Errorf("eval: pairs line %d: claim and evidence are required", number)
		}
		pairs = append(pairs, model.Pair{Claim: entry.Claim, Evidence: entry.Evidence})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("eval: read pairs: %w", err)
	}
	if len(pairs) == 0 {
		return nil, fmt.Errorf("eval: %s has no pairs", path)
	}
	return pairs, nil
}

// WritePairsAtomic keeps claim/evidence text in an opt-in local JSONL file, separate from the content-free report.
func WritePairsAtomic(path string, pairs []model.Pair) error {
	var data bytes.Buffer
	encoder := json.NewEncoder(&data)
	for _, pair := range pairs {
		if err := encoder.Encode(pair); err != nil {
			return fmt.Errorf("eval: encode pairs: %w", err)
		}
	}
	return WriteFileAtomic(path, data.Bytes())
}
