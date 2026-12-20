//go:build !darwin || !cgo || !metal

package train

import "fmt"

func newMetal(config, shape) (accelerator, error) {
	return nil, fmt.Errorf("Metal requires macOS and make cli-metal (build/pillm-metal)")
}
