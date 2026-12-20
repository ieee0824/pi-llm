//go:build !darwin || !cgo || !metal

package train

import (
	"fmt"
	"io"
)

func newMetal(config, shape) (accelerator, error) {
	return nil, fmt.Errorf("Metal requires macOS and make cli-metal (build/pillm-metal)")
}

func trainPixel([]string) error { return fmt.Errorf("pixel training requires make cli-metal") }
func comparePixels(string, io.Writer) error {
	return fmt.Errorf("pixel comparison requires make cli-metal")
}
