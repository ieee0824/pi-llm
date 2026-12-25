//go:build qwenstudy

package main

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

func routeShard(i int) string { return fmt.Sprintf("route-%03d", i) }
func routePrompts() []string {
	var ps []string
	for i, task := range [][2]string{
		{"drop columns containing only blanks", "空白しかない列を取り除く"}, {"calculate the median of five integers", "5つの整数の中央値を計算する"}, {"select rows in descending date order", "日付の降順で行を取得する"}, {"combine adjacent text fields", "隣り合う文字列の欄をつなぐ"},
		{"find the number of days in a given month", "指定した月の日数を調べる"}, {"return the weekday of the first day of a year", "元日の曜日を求める"}, {"format a date in the form DD/MM/YYYY", "日付をDD/MM/YYYYに整形する"}, {"add a week to a given date", "指定した日付に1週間を足す"},
		{"compute the harmonic mean of positive integers", "正の整数の調和平均を計算する"}, {"generate the first twenty powers of three", "3の累乗を先頭から20個生成する"}, {"compute the dot product of two 3D vectors", "二つの3次元ベクトルの内積を求める"}, {"sum the main diagonal of a matrix", "正方行列の対角和を計算する"},
		{"compute the midpoint of two points", "2点の中点を求める"}, {"return the corners of a square from its center and side length", "中心と辺の長さから正方形の頂点を求める"}, {"rotate a point by 90 degrees around the origin", "点を原点中心に90度回転する"}, {"calculate the area of a trapezoid", "台形の面積を計算する"},
	} {
		for j, lang := range []string{"C", "Go", "Rust", "JavaScript", "Java", "Python", "C++", "Ruby"} {
			en := []string{"Show me how to %s in %s. Explain each step.", "Write a function to %s in %s. Code only.", "How can I %s in %s? Give an example.", "I need to %s in %s. Illustrate with a short program."}
			ja := []string{"%sを使って%s方法を説明して。", "%sで%sコードとテストを書いて。", "%sで%s例を見せて。", "%sで%s関数を書いて。コードだけ。"}
			ps = append(ps, fmt.Sprintf(en[(i+3*j)%4], task[0], lang), fmt.Sprintf(ja[(i+j)%4], lang, task[1]))
		}
	}
	if len(ps) != teacherBatch*4 {
		panic("route count")
	}
	gen := rand.New(rand.NewPCG(146, 79))
	gen.Shuffle(len(ps), func(i, j int) { ps[i], ps[j] = ps[j], ps[i] })
	return ps
}
func routedataStudy() {
	ps := routePrompts()
	taken := map[string]bool{}
	for _, g := range [][]string{teacherPrompts(), morePrompts(), broadPrompts(), ps} {
		for _, p := range g {
			if taken[p] {
				panic("duplicate")
			}
			taken[p] = true
		}
	}
	for _, f := range []string{"/holdout.txt", "/holdout2.txt"} {
		for _, p := range strings.Split(strings.TrimSpace(string(read(studyDir+f))), "\n") {
			if taken[p] {
				panic("overlap")
			}
		}
	}
	fmt.Printf("route=%d unique_all=%d no exact overlap with two reserved test sets\n", len(ps), len(taken))
	runTeacher(ps, 192, routeShard)
}
