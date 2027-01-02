// Command report prints run.sh's values as a Markdown table: each transport's median of the rounds, with the lowest and highest, and the in-process median against the pipe's.
//
//	./android-ipc/run.sh DIR | go run ./android-ipc/report
package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
)

func main() {
	type row struct{ name, metric string }
	var rows []row
	values := map[row]map[string][]float64{}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		f := strings.Split(in.Text(), ",")
		if len(f) != 4 {
			log.Fatalf("not a value: %q", in.Text())
		}
		v, err := strconv.ParseFloat(f[3], 64)
		if err != nil {
			log.Fatal(err)
		}
		r := row{f[1], f[2]}
		if values[r] == nil {
			rows = append(rows, r)
			values[r] = map[string][]float64{}
		}
		values[r][f[0]] = append(values[r][f[0]], v)
	}
	if err := in.Err(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("| Case | Metric | Pipe | In process | Change |\n| --- | --- | ---: | ---: | ---: |")
	for _, r := range rows {
		pipe, pipeCell := median(values[r]["pipe"])
		in, inCell := median(values[r]["inprocess"])
		fmt.Printf("| %s | %s | %s | %s | %+.0f%% |\n", r.name, r.metric, pipeCell, inCell, (in/pipe-1)*100)
	}
}

func median(v []float64) (float64, string) {
	if len(v) == 0 {
		log.Fatal("a transport has no value of a metric the other has")
	}
	slices.Sort(v)
	m := v[len(v)/2]
	if len(v)%2 == 0 {
		m = (m + v[len(v)/2-1]) / 2
	}
	return m, fmt.Sprintf("%.1f (%.1f–%.1f)", m, v[0], v[len(v)-1])
}
