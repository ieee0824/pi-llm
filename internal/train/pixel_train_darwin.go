//go:build darwin && cgo && metal

package train

import (
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func trainPixel(args []string) error {
	fs := flag.NewFlagSet("train pixel", flag.ContinueOnError)
	run := fs.String("run", "pixel", "new directory under build/train")
	modes := fs.String("modes", "ABCD", "A characters, B bytes, C RGB, D UTF-8")
	steps := fs.Int("steps", 64, "updates per run (minimum 5)")
	seeds := fs.Int("seeds", 3, "number of seeds starting at 42")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || !filepath.IsLocal(*run) || filepath.Base(*run) != *run || *run == "." || *steps < 5 || *steps > 100000 || *seeds < 1 || *seeds > 100 || *modes == "" {
		return fmt.Errorf("invalid pixel training flags")
	}
	for _, m := range *modes {
		if !strings.ContainsRune("ABCD", m) || strings.Count(*modes, string(m)) != 1 {
			return fmt.Errorf("invalid or duplicate mode %c", m)
		}
	}
	alpha, train, valid, err := pixelCorpus()
	if err != nil {
		return err
	}
	dev, err := newMetal(config{}, shape{})
	if err != nil {
		return err
	}
	defer dev.close()
	dir := filepath.Join("build/train", *run)
	if err = os.MkdirAll("build/train", 0755); err != nil {
		return err
	}
	if err = os.Mkdir(dir, 0755); err != nil {
		return err
	}
	log, err := os.Create(dir + "/training.csv")
	if err != nil {
		return err
	}
	defer log.Close()
	fmt.Fprintln(log, "mode,seed,steps,params,ffn,train_bytes_timed,ms_step,bytes_sec,peak_arena_bytes,eval_bytes,bpb")
	for i := range *seeds {
		for j := range len(*modes) {
			mode := string((*modes)[(i+j)%len(*modes)])
			c := codec(mode, alpha)
			seed := 42 + i
			m := c.model(seed, 96, 0)
			gpu := dev.(*metalDevice)
			gpu.graph = nil
			opt := newOptimizer(m)
			rng := rand.New(rand.NewPCG(uint64(seed), 15))
			var start time.Time
			var timed, peak int
			batch := make([][]symbol, 4)
			for step := range *steps {
				if step == 4 {
					start = time.Now()
				}
				n := 0
				for k := range batch {
					s := train[rng.IntN(len(train))]
					batch[k] = c.encode(s)
					n += len(s) - 3
				}
				_, err := gpu.pixelBatch(m, c, batch, true)
				if err != nil {
					return err
				}
				peak = max(peak, gpu.size*4)
				rate := .001 * min(1, float64(step+1)/8)
				if err := opt.update(n, step, rate, true); err != nil {
					return err
				}
				if step >= 4 {
					timed += n
				}
			}
			elapsed := time.Since(start).Seconds()
			var loss float64
			var total int
			for off := 0; off < len(valid); off += len(batch) {
				for k := range batch {
					s := valid[off+k]
					batch[k] = c.encode(s)
					total += len(s) - 3
				}
				result, err := gpu.pixelBatch(m, c, batch, false)
				if err != nil {
					return err
				}
				loss += result.loss
			}
			path := fmt.Sprintf("%s/%s-%d", dir, mode, seed)
			if err = m.export(path + ".safetensors"); err != nil {
				return err
			}
			if err = saveJSON(path+".json", c); err != nil {
				return err
			}
			line := fmt.Sprintf("%s,%d,%d,%d,%d,%d,%.5f,%.2f,%d,%d,%.7f", mode, seed, *steps, m.count(), m.f, timed, elapsed*1000/float64(*steps-4), float64(timed)/elapsed, peak, total, loss/math.Ln2/float64(total))
			fmt.Println(line)
			if _, err = fmt.Fprintln(log, line); err != nil {
				return err
			}
		}
	}
	return log.Sync()
}
