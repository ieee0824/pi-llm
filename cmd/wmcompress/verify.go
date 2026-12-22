package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/ieee0824/pi-llm/internal/prepare"
)

func checkImage(v variant, id, hash string) {
	program := work + "packed" + v.suffix()
	sourceFile := work + id + ".wm4"
	require(sha(read(sourceFile)) == hash, "wrong compressed file %s", id)
	h := sha256.New()
	cmd := exec.Command(program, "dump", sourceFile)
	cmd.Stdout = h
	cmd.Stderr = os.Stderr
	check(cmd.Run())
	digest := fmt.Sprintf("%x", h.Sum(nil))
	require(digest == metadata(v).DecodedSHA256, "reconstruction error %s: %s", id, digest)
	fmt.Printf("%s,%s,%s\n", id, hash, digest)
}

func verify(row bool) {
	fmt.Println("format,file_sha256,expanded_sha256")
	var packs []packing
	if row {
		check(json.Unmarshal(read(work+"row.json"), &packs))
		require(len(packs) == len(rowComparison), "unexpected row count")
	} else {
		for _, v := range variants("all") {
			if v.Method != 0 {
				checkImage(v, v.Name, metadata(v).SHA256)
			}
		}
		check(json.Unmarshal(read(work+"packed.json"), &packs))
		require(len(packs) == len(comparison)*2, "unexpected packing count")
	}
	for _, p := range packs {
		name, _, _ := strings.Cut(p.ID, "-")
		checkImage(variants(name)[0], p.ID, p.SHA256)
	}
}

func complete(id, s string) string {
	name, format := splitModel(id)
	require(name != "all", "select one model")
	v := variants(name)[0]
	input, err := prepare.HundredPrompt(s)
	check(err)
	program, model := "packed", work+id+".wm4"
	if v.Method == 0 {
		require(format == "", "INT8 model cannot be grouped")
		program, model = "score", v.raw()
	}
	return s + strings.TrimSpace(string(native(program+v.suffix(), "sample", model, input)))
}

func qemuCheck(id string) {
	active := id
	if id == "compare" {
		active = "Q4-row"
	}
	name, _ := splitModel(active)
	v := variants(name)[0]
	kind := "hundred"
	if v.folded() {
		kind = "merged"
	}
	log := read(work + id + "/" + kind + "/kernel.log")
	expected := complete(active, "吾輩は猫である。")
	require(bytes.Contains(log, []byte("\r\n"+expected+"\r\n")), "ARM output differs for %s, Mac expected %s", id, expected)
	fmt.Printf("%s ARM = Mac  %s\n", id, expected)
}
