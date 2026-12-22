package prepare

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
)

// The format fixes the six features, their order, the 31 prompt slots,
// a cosine scale of 12 and the half-sigmoid mapping to a mixture weight.
const RecallFormat = "pixel-a-w2-recall31-v1"

type RecallConfig struct {
	Format, Weight, Metadata string
	Coefficients             []*float64 // A JSON null must not silently become zero.
}

// ReadRecallWeights checks both files before exporting or using a learned mixture.
func ReadRecallWeights(path, file string) ([7]float64, error) {
	var w [7]float64
	data, err := os.ReadFile(file)
	if err != nil {
		return w, err
	}
	var cfg RecallConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return w, fmt.Errorf("--recall-weights: %w", err)
	}
	if cfg.Format != RecallFormat || len(cfg.Coefficients) != len(w) {
		return w, fmt.Errorf("invalid --recall-weights format or coefficient count")
	}
	for i, v := range cfg.Coefficients {
		if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
			return w, fmt.Errorf("invalid recall coefficient %d", i)
		}
		w[i] = *v
	}
	for _, f := range []struct{ suffix, hash string }{{".json", cfg.Metadata}, {".safetensors", cfg.Weight}} {
		raw, err := os.ReadFile(path + f.suffix)
		if err != nil {
			return w, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(raw)) != f.hash {
			return w, fmt.Errorf("--recall-weights does not match %s", path+f.suffix)
		}
	}
	return w, nil
}
