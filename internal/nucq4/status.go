package nucq4

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func Commas(v int) string {
	s := strconv.Itoa(v)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
func choice(b bool, yes, no string) string {
	if b {
		return yes
	}
	return no
}

// Summary only reads counters. In particular it must never switch arithmetic
// settings, prepare a panel, or invalidate an active session.
func (q *Channel) Summary(h Hello) (string, error) {
	limits, err := q.Limits()
	if err != nil {
		return "", err
	}
	mode, err := q.Mode()
	if err != nil {
		return "", err
	}
	mem, err := q.Memory(h.Pages)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	show := func(s string, args ...any) { fmt.Fprintf(&out, s+"\n", args...) }
	show("Qwen4-35B-A3B  %s  %d/%d  VNNI %d", choice(h.Pages == Pages, "生成可能", "転送待ち"), h.Pages, Pages, h.Wide)
	show("コンテキスト %s位置  最大出力 %sトークン", Commas(limits.Context), Commas(limits.Output))
	show("CPU %dスレッド  方式 %s  %s  詳細検査 %s", mode.Width, mode.Name, choice(mode.SMP > 0, fmt.Sprint("SMP ", mode.SMP), "従来版"), choice(mode.Audit == 1, "あり", "なし"))
	const gib = 1 << 30
	show("重み %.3f GiB  UEFIの空き %.3f GiB", float64(mem.Allocated)/gib, float64(mem.Free)/gib)
	if mode.SMP != 2 {
		return out.String(), nil
	}
	p := plans[mode.Name]
	packed, err := q.Counts("Q4 PACKED", 2)
	if err != nil {
		return "", err
	}
	switch {
	case packed[0] == panelBytes && packed[1] == 415 && h.Pages == Pages:
		show("重みの追加配置 %.3f GiB  415行列  %s", float64(panelBytes)/gib, choice(p.packed, "使用中", "待機中"))
	case packed[0] == 0 && packed[1] == 0 && !p.packed:
		show("重みの追加配置なし")
	default:
		return "", errors.New("重みとCPU設定が一致しません")
	}
	if ok, err := q.views(p, false); err != nil {
		return "", err
	} else if !ok {
		return "", errors.New("missing packed views")
	}
	if p.extra() != 0 {
		show("継続生成用に使用中の追加配置 %.3f GiB", float64(p.extra())/gib)
	}
	head, err := q.Prefix("")
	if err != nil {
		return "", err
	}
	var groups Groups
	if head.Supported {
		show("共通部分の再利用 %s  %.2f MiB  前回 %d 個", choice(head.Enabled, "有効", "無効"), float64(head.Bytes)/(1<<20), head.Skipped)
		groups, err = q.Prefill("")
		if err != nil {
			return "", err
		}
		if groups.Name != "" && groups.Name != "off" && (mode.Width != 4 || !(p.selectable || mode.Name == "sfast" && slices.Index(Prefills, groups.Name) < 7)) {
			return "", errors.New("invalid prefill mode")
		}
	} else if p.seeded {
		return "", errors.New("方式とEFIが一致しません")
	}
	spec := -1
	var counts []int
	if limits == CurrentLimits {
		spec, err = q.Spec()
		if err != nil {
			return "", err
		}
		if spec >= 0 {
			counts, err = q.DraftCounts()
			if err != nil {
				return "", err
			}
		}
	}
	var batch Batch
	var actual []int
	if mode.Name == Fast {
		batch, err = q.Batch()
		if err != nil {
			return "", err
		}
		if batch.Width > 0 {
			supported, ready, err := q.Guide()
			if err != nil {
				return "", err
			}
			if supported {
				indexed, err := q.Indexed()
				if err != nil {
					return "", err
				}
				show("OpenCode固定説明の256トークン  %s", choice(ready, "保存済み", "未保存"))
				show("会話の長文用索引  %s", choice(indexed, "先頭から保持", "要求の長さに応じて切り替え"))
			}
			show("入力処理の設定  最大%d位置  フラグ%d", batch.Width, batch.Flags)
			if groups.Name == "mix4" {
				actual, err = q.Last("BATCH", 6)
				if err != nil {
					return "", err
				}
				if actual != nil {
					v := actual
					flags := batch.Flags
					n := 2*groups.Two + 4*groups.Four
					if v[0] > MaxContext || v[1] > MaxContext || v[2] >= MaxContext ||
						batch.Width < 8 && v[0] != 0 || batch.Width < 16 && v[1] != 0 || 2*v[0]+4*v[1] > groups.Four ||
						v[3] > 80*n || v[4] > 320*n || v[5] > 560*groups.Four ||
						flags&8 == 0 && v[3] != 0 || flags&(16|64|128) == 0 && v[4] != 0 || flags&32 == 0 && v[5] != 0 {
						return "", errors.New("invalid BATCH counts")
					}
					show("入力の計算方式 %s  前回 2位置×%d組、4位置×%d組、8位置×%d組、16位置×%d組  進捗送信%s回", groups.Name, groups.Two, groups.Four-2*v[0]-4*v[1], v[0], v[1], Commas(v[2]))
				}
			}
		}
	}
	if actual == nil && groups.Name != "" {
		show("入力の計算方式 %s  前回 2位置×%d組、4位置×%d組", groups.Name, groups.Two, groups.Four)
	}
	if mode.Name == Fast {
		opt, err := q.Opt()
		if err != nil {
			return "", err
		}
		if opt != "" {
			show("Vの選択方式 %s  Q8の行列分割 %s", opt[:1], opt[2:])
		}
	}
	if spec >= 0 {
		label := []string{"off", "pair", "auto", "strict", "診断2位置", "診断4位置"}[spec]
		show("先読み設定 %s  前回 2位置×%d組、4位置×%d組  候補%d個中%d個採択", label, counts[0], counts[1], counts[2], counts[3])
		if groups.Name == "mix4" {
			groups.Two += counts[0]
			groups.Four += counts[1]
		}
	}
	if groups.Name != "" {
		if err = q.batchStatus(mode.Name, groups, actual, show); err != nil {
			return "", err
		}
	}
	return out.String(), nil
}

func (q *Channel) batchStatus(name string, g Groups, actual []int, show func(string, ...any)) error {
	p := plans[name]
	jobs := g.Two + g.Four
	positions := 2*g.Two + 4*g.Four
	if p.joint {
		a, err := q.Last("JOINT", 3)
		if err != nil {
			return err
		}
		if a != nil {
			if a[1] == 0 || a[1] > 51*MaxContext || a[2] < a[1] || a[2] > 2*a[1] || a[0] == 0 || a[0] > 303*MaxContext-a[2] {
				return errors.New("invalid JOINT counts")
			}
			show("前回の複数行列　%s組で%s　入力変換を%s回削減", Commas(a[1]), choice(name[0] == 'j', "入力と作業指示を共用", "入力を共用"), Commas(a[2]))
		}
	}
	mix := strings.HasPrefix(g.Name, "mix")
	if p.group && (g.Name == "share4" || g.Name == "both4" || mix) {
		a, err := q.Last("EXPERT", 3)
		if err != nil {
			return err
		}
		if a != nil {
			extra := 0
			if actual != nil {
				extra = actual[0] + 3*actual[1]
			}
			if a[0] != 40*(jobs-extra) || a[1] != 40*positions || a[2] > 4*a[1] {
				return errors.New("invalid EXPERT counts")
			}
			show("前回の専門家　同じ ID の %s組を%sに計算", Commas(a[2]), choice(p.decode || name == "p-tvfast" || name == "kp-tvfast", "2位置ずつ同時", "同じCPUで順次"))
		}
	}
	if mix {
		a, err := q.Last("MIXER", 4)
		if err != nil {
			return err
		}
		if a != nil {
			want := []int{80 * jobs, 80 * positions, 80 * jobs, 80 * positions}
			if g.Name == "mixb4" {
				clear(want[:2])
			}
			if g.Name == "mixq4" {
				clear(want[2:])
			}
			if !slices.Equal(a, want) {
				return errors.New("invalid MIXER counts")
			}
			show("前回の HC　Q8 で %s 回、BF16 で %s 回の行列処理を集約", Commas(a[0]), Commas(a[2]))
		}
	}
	return nil
}
