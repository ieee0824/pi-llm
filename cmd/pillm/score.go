package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func pairedData() error {
	f, e := os.Open("build/hundred/dataset.json")
	if e != nil {
		return e
	}
	defer f.Close()
	d := json.NewDecoder(f)
	if tok, e := d.Token(); e != nil || tok != json.Delim('[') {
		return fmt.Errorf("expected dataset array")
	}
	var data bytes.Buffer
	for i := range 256 {
		var row []uint16
		if e = d.Decode(&row); e != nil {
			return e
		}
		if len(row) < 64 {
			return fmt.Errorf("short row %d", i)
		}
		if i >= 128 {
			if e = binary.Write(&data, binary.LittleEndian, row[:64]); e != nil {
				return e
			}
		}
	}
	_, e = data.WriteTo(os.Stdout)
	return e
}

func fixedPair() error {
	names := []string{"hundred", "merged"}
	var values [2][]float64
	var first [2]string
	for i := range 4 {
		for j := range 2 {
			k := (i + j) % 2
			dir := "build/" + names[k] + "/fixed"
			if e := checkImage(dir+".img", "吾輩は猫である。"); e != nil {
				return e
			}
			b, e := os.ReadFile(dir + ".log")
			if e != nil {
				return e
			}
			lines := strings.Split(string(b), "\r\n")
			if i == 0 {
				first[k] = lines[1]
			} else if first[k] != lines[1] {
				return fmt.Errorf("inconsistent output %s", names[k])
			}
			m := stats.FindStringSubmatch(lines[2])
			if len(m) != 3 || m[1] != "16" {
				return fmt.Errorf("expected 16 tokens")
			}
			us, e := strconv.Atoi(m[2])
			if e != nil {
				return e
			}
			if e = os.WriteFile(fmt.Sprintf("%s%d.log", dir, i), b, 0644); e != nil {
				return e
			}
			values[k] = append(values[k], 16e6/float64(us))
		}
	}
	a, b := measure(values[0]).Median, measure(values[1]).Median
	fmt.Printf("QEMU median (tok/s) 100M %.3f, 45M %.3f, ratio %.3f\n", a, b, b/a)
	return nil
}
