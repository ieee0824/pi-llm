//go:build darwin && cgo && metal

package train

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func trainPixel(args []string) error {
	fs := flag.NewFlagSet("train pixel", flag.ContinueOnError)
	run := fs.String("run", "pixel", "new directory under build/train")
	modes := fs.String("modes", "ABCD", "A characters, B bytes, C RGB, D UTF-8")
	curve := fs.Bool("curve", false, "track validation BPB and save the best checkpoint")
	prior := fs.String("cooldown-from", "", "start a new AdamW phase with cosine decay from a pixel run directory")
	startSeed := fs.Int("seed", 42, "first training seed")
	steps := fs.Int("steps", 64, "updates per run (minimum 5)")
	seeds := fs.Int("seeds", 3, "number of consecutive seeds")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *startSeed < 0 || *startSeed > 1<<30 || (*prior != "" && *steps < 16) || !filepath.IsLocal(*run) || filepath.Base(*run) != *run || *run == "." || *steps < 5 || *steps > 100000 || *seeds < 1 || *seeds > 100 || *modes == "" {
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
	var history *os.File
	if *curve {
		history, err = os.Create(dir + "/curve.csv")
		if err != nil {
			return err
		}
		defer history.Close()
		if err = os.Mkdir(dir+"/best", 0755); err != nil {
			return err
		}
		fmt.Fprintln(history, "mode,seed,step,interval_train_bpb,dev_bpb,train_seconds")
	}
	for i := range *seeds {
		for j := range len(*modes) {
			mode := string((*modes)[(i+j)%len(*modes)])
			c := codec(mode, alpha)
			seed := *startSeed + i
			m := c.model(seed, 96, 0)
			offset := 0
			period := 256
			if *prior != "" {
				offset, err = loadCoolingStart(m, c, seed, *prior)
				if err != nil {
					return err
				}
				period = 128
			}
			gpu := dev.(*metalDevice)
			gpu.graph = nil
			opt := newOptimizer(m)
			rng := rand.New(rand.NewPCG(uint64(seed), 15))
			for range offset * 4 {
				rng.IntN(len(train))
			}
			var start time.Time
			var paused time.Duration
			var trainLoss float64
			var trainBytes int
			best := math.Inf(1)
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
				result, err := gpu.pixelBatch(m, c, batch, true)
				if err != nil {
					return err
				}
				trainLoss += result.loss
				trainBytes += n
				peak = max(peak, gpu.size*4)
				rate := .001 * min(1, float64(step+1)/8)
				if *prior != "" {
					rate = .0005 * min(1, float64(step+1)/8) * (.5 + .5*math.Cos(math.Pi*float64(max(0, step-7))/float64(*steps-8)))
				}
				if err := opt.update(n, step, rate, true); err != nil {
					return err
				}
				if step >= 4 {
					timed += n
				}
				if *curve && ((step+1 == 64 && offset == 0) || (step+1)%period == 0 || step+1 == *steps) {
					now := time.Now()
					evaluation, err := gpu.assess(m, c, valid)
					if err != nil {
						return err
					}
					bpb := evaluation.BPB
					if bpb < best {
						path := fmt.Sprintf("%s/best/%s-%d", dir, mode, seed)
						if err = m.export(path + ".safetensors"); err != nil {
							return err
						}
						if err = saveJSON(path+".json", c); err != nil {
							return err
						}
						best = bpb
					}
					line := fmt.Sprintf("%s,%d,%d,%.7f,%.7f,%.3f", mode, seed, offset+step+1, trainLoss/math.Ln2/float64(trainBytes), bpb, (now.Sub(start) - paused).Seconds())
					if _, err = fmt.Fprintln(history, line); err != nil {
						return err
					}
					fmt.Println(line)
					trainLoss, trainBytes = 0, 0
					paused += time.Since(now)
				}
			}
			elapsed := (time.Since(start) - paused).Seconds()
			evaluation, err := gpu.assess(m, c, valid)
			if err != nil {
				return err
			}
			path := fmt.Sprintf("%s/%s-%d", dir, mode, seed)
			if err = m.export(path + ".safetensors"); err != nil {
				return err
			}
			if err = saveJSON(path+".json", c); err != nil {
				return err
			}
			line := fmt.Sprintf("%s,%d,%d,%d,%d,%d,%.5f,%.2f,%d,%d,%.7f", mode, seed, offset+*steps, m.count(), m.f, timed, elapsed*1000/float64(*steps-4), float64(timed)/elapsed, peak, evaluation.Bytes, evaluation.BPB)
			fmt.Println(line)
			if _, err = fmt.Fprintln(log, line); err != nil {
				return err
			}
		}
	}
	return log.Sync()
}

// A new phase resumes only the weights and the deterministic data stream.
// The previous trainer does not persist Adam moments for pixel models.
func loadCoolingStart(m *model, c pixelCodec, seed int, dir string) (int, error) {
	f, err := os.Open(filepath.Join(dir, "training.csv"))
	if err != nil {
		return 0, err
	}
	defer f.Close()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return 0, err
	}
	for _, row := range records {
		if len(row) < 4 || row[0] != c.Mode || row[1] != strconv.Itoa(seed) {
			continue
		}
		steps, err := strconv.Atoi(row[2])
		if err != nil || steps < 1 || steps > 1000000 || row[3] != strconv.Itoa(m.count()) {
			return 0, fmt.Errorf("invalid prior pixel run for %s-%d", c.Mode, seed)
		}
		prefix := filepath.Join(dir, fmt.Sprintf("%s-%d", c.Mode, seed))
		raw, err := os.ReadFile(prefix + ".json")
		if err != nil {
			return 0, err
		}
		var meta pixelCodec
		if json.Unmarshal(raw, &meta) != nil || meta.Mode != c.Mode || meta.Alphabet != c.Alphabet {
			return 0, fmt.Errorf("pixel codec mismatch for %s", prefix)
		}
		return steps, m.load(prefix + ".safetensors")
	}
	return 0, fmt.Errorf("no completed %s-%d in %s", c.Mode, seed, dir)
}
