package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

// reorderArgs 把 flag 挪到位置参数前面，这样写 "go-treediff A B -q" 也能用。
func reorderArgs(args []string) []string {
	boolFlags := map[string]bool{"-hash": true, "--hash": true, "-all": true, "--all": true, "-q": true, "--q": true}
	var flags, pos []string
	i := 0
	for i < len(args) {
		a := args[i]
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			if !boolFlags[a] && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				flags = append(flags, args[i+1])
				i += 2
				continue
			}
			i++
		} else {
			pos = append(pos, a)
			i++
		}
	}
	return append(flags, pos...)
}

func main() {
	os.Args = append([]string{os.Args[0]}, reorderArgs(os.Args[1:])...)
	byHash := flag.Bool("hash", false, "大小相同时再比 SHA256，慢但准")
	ignore := flag.String("ignore", ".git,node_modules", "忽略这些目录或路径，逗号分隔")
	showSame := flag.Bool("all", false, "把相同的文件也列出来")
	maxSize := flag.Int64("maxsize", 0, "超过这么多字节就不比哈希了，0 表示不限")
	quiet := flag.Bool("q", false, "只输出汇总")

	flag.Usage = func() {
		fmt.Fprint(os.Stderr, `go-treediff - 比较两个目录的差异

  go-treediff 目录A 目录B
  go-treediff -hash 备份 原始           逐字节确认内容一致
  go-treediff -ignore ".git,dist" A B

退出码: 0 完全一致，2 有差异，1 出错

参数:
`)
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(1)
	}

	opt := Options{
		ByHash:  *byHash,
		Ignore:  splitCSV(*ignore),
		MaxSize: *maxSize,
	}

	changes, err := Diff(flag.Arg(0), flag.Arg(1), opt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "出错:", err)
		os.Exit(1)
	}

	if !*quiet {
		for _, c := range changes {
			if c.Kind == Same && !*showSame {
				continue
			}
			switch c.Kind {
			case OnlyLeft:
				fmt.Printf("< %s  (%d 字节)\n", c.Rel, c.LeftSize)
			case OnlyRight:
				fmt.Printf("> %s  (%d 字节)\n", c.Rel, c.RightSize)
			case Differ:
				fmt.Printf("! %s  (%d -> %d 字节，%s)\n", c.Rel, c.LeftSize, c.RightSize, c.Reason)
			default:
				fmt.Printf("= %s\n", c.Rel)
			}
		}
	}

	s := Summarize(changes)
	fmt.Fprintf(os.Stderr, "\n只在左边 %d  只在右边 %d  内容不同 %d  相同 %d\n",
		s.OnlyLeft, s.OnlyRight, s.Differ, s.Same)

	if !opt.ByHash && s.Differ+s.OnlyLeft+s.OnlyRight == 0 {
		fmt.Fprintln(os.Stderr, "提示: 只比了文件大小，加 -hash 才能确认内容真的一样")
	}

	if !s.Identical() {
		os.Exit(2)
	}
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
