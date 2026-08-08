package main

import (
	"os"
	"path/filepath"
	"testing"
)

// 按 map 描述建一棵目录树
func makeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func find(cs []Change, rel string) *Change {
	for i := range cs {
		if cs[i].Rel == rel {
			return &cs[i]
		}
	}
	return nil
}

func TestIdentical(t *testing.T) {
	files := map[string]string{"a.txt": "hello", "sub/b.txt": "world"}
	l := makeTree(t, files)
	r := makeTree(t, files)

	cs, err := Diff(l, r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !Summarize(cs).Identical() {
		t.Errorf("两棵一样的树该判定为一致: %+v", Summarize(cs))
	}
}

func TestOnlyLeftRight(t *testing.T) {
	l := makeTree(t, map[string]string{"a.txt": "x", "only-left.txt": "y"})
	r := makeTree(t, map[string]string{"a.txt": "x", "only-right.txt": "z"})

	cs, err := Diff(l, r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if c := find(cs, "only-left.txt"); c == nil || c.Kind != OnlyLeft {
		t.Errorf("该标成只在左边: %+v", c)
	}
	if c := find(cs, "only-right.txt"); c == nil || c.Kind != OnlyRight {
		t.Errorf("该标成只在右边: %+v", c)
	}

	s := Summarize(cs)
	if s.OnlyLeft != 1 || s.OnlyRight != 1 || s.Same != 1 {
		t.Errorf("汇总不对: %+v", s)
	}
}

func TestSizeDiffer(t *testing.T) {
	l := makeTree(t, map[string]string{"a.txt": "short"})
	r := makeTree(t, map[string]string{"a.txt": "much longer content"})

	cs, _ := Diff(l, r, Options{})
	c := find(cs, "a.txt")
	if c == nil || c.Kind != Differ {
		t.Fatalf("大小不同该判为不同: %+v", c)
	}
	if c.LeftSize == c.RightSize {
		t.Error("两边大小该不一样")
	}
}

// 这是这个工具的核心价值：大小一样内容不一样，不比哈希是发现不了的
func TestSameSizeDifferentContent(t *testing.T) {
	l := makeTree(t, map[string]string{"a.txt": "AAAAA"})
	r := makeTree(t, map[string]string{"a.txt": "BBBBB"})

	// 不开 hash 会误判成相同
	cs, _ := Diff(l, r, Options{})
	if c := find(cs, "a.txt"); c.Kind != Same {
		t.Errorf("不比哈希时只看大小，该判成相同: %+v", c)
	}

	// 开了 hash 才能发现
	cs, _ = Diff(l, r, Options{ByHash: true})
	if c := find(cs, "a.txt"); c.Kind != Differ {
		t.Errorf("比哈希该发现内容不同: %+v", c)
	}
}

func TestHashSameContent(t *testing.T) {
	l := makeTree(t, map[string]string{"a.txt": "same content here"})
	r := makeTree(t, map[string]string{"a.txt": "same content here"})

	cs, _ := Diff(l, r, Options{ByHash: true})
	if c := find(cs, "a.txt"); c.Kind != Same {
		t.Errorf("内容一样该判成相同: %+v", c)
	}
}

// 超过 maxsize 的文件跳过哈希，但要在 Reason 里说清楚
func TestMaxSizeSkipsHash(t *testing.T) {
	l := makeTree(t, map[string]string{"big.bin": "AAAAAAAAAA"})
	r := makeTree(t, map[string]string{"big.bin": "BBBBBBBBBB"})

	cs, _ := Diff(l, r, Options{ByHash: true, MaxSize: 5})
	c := find(cs, "big.bin")
	if c.Kind != Same {
		t.Errorf("超过上限该跳过哈希判成相同: %+v", c)
	}
	if c.Reason == "" {
		t.Error("跳过哈希时该说明原因，否则用户会以为真的比过了")
	}
}

func TestIgnoreDir(t *testing.T) {
	l := makeTree(t, map[string]string{
		"a.txt":             "x",
		".git/config":       "junk",
		"node_modules/x.js": "junk",
	})
	r := makeTree(t, map[string]string{"a.txt": "x"})

	cs, _ := Diff(l, r, Options{Ignore: []string{".git", "node_modules"}})
	if !Summarize(cs).Identical() {
		t.Errorf("忽略的目录不该产生差异: %+v", cs)
	}
}

// 忽略 "src" 不该把 "mysrcfile.go" 也干掉
func TestIgnoreMatchesWholeSegment(t *testing.T) {
	l := makeTree(t, map[string]string{"mysrcfile.go": "x", "src/a.go": "y"})
	r := makeTree(t, map[string]string{})

	cs, _ := Diff(l, r, Options{Ignore: []string{"src"}})
	if find(cs, "src/a.go") != nil {
		t.Error("src 目录该被忽略")
	}
	if find(cs, "mysrcfile.go") == nil {
		t.Error("mysrcfile.go 不该被误伤")
	}
}

func TestIgnoreEmptyPattern(t *testing.T) {
	l := makeTree(t, map[string]string{"a.txt": "x"})
	r := makeTree(t, map[string]string{})

	// 空的忽略项不该把所有文件都忽略掉
	cs, _ := Diff(l, r, Options{Ignore: []string{"", "  "}})
	if find(cs, "a.txt") == nil {
		t.Error("空的忽略项不该忽略掉所有东西")
	}
}

func TestNestedDirs(t *testing.T) {
	l := makeTree(t, map[string]string{"a/b/c/deep.txt": "x"})
	r := makeTree(t, map[string]string{"a/b/c/deep.txt": "x"})

	cs, _ := Diff(l, r, Options{ByHash: true})
	if find(cs, "a/b/c/deep.txt") == nil {
		t.Errorf("深层文件没扫到: %+v", cs)
	}
	if !Summarize(cs).Identical() {
		t.Error("该判定为一致")
	}
}

// 路径分隔符要统一成 /，否则 Windows 上两边对不上
func TestPathsUseSlash(t *testing.T) {
	root := makeTree(t, map[string]string{"a/b.txt": "x"})
	m, err := Scan(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m["a/b.txt"]; !ok {
		t.Errorf("路径该用正斜杠: %v", m)
	}
}

func TestEmptyDirs(t *testing.T) {
	l := t.TempDir()
	r := t.TempDir()
	cs, err := Diff(l, r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 0 {
		t.Errorf("两个空目录该没有差异: %v", cs)
	}
	if !Summarize(cs).Identical() {
		t.Error("两个空目录该判定为一致")
	}
}

func TestNotADir(t *testing.T) {
	root := makeTree(t, map[string]string{"a.txt": "x"})
	if _, err := Scan(filepath.Join(root, "a.txt"), Options{}); err == nil {
		t.Error("传文件路径该报错")
	}
}

func TestMissingDir(t *testing.T) {
	if _, err := Scan(filepath.Join(t.TempDir(), "根本不存在"), Options{}); err == nil {
		t.Error("目录不存在该报错")
	}
	if _, err := Diff(filepath.Join(t.TempDir(), "没有"), t.TempDir(), Options{}); err == nil {
		t.Error("左边目录不存在该报错")
	}
}

// 输出顺序必须稳定，不然每次跑结果都不一样没法对比
func TestStableOrder(t *testing.T) {
	files := map[string]string{
		"z.txt": "1", "a.txt": "2", "m/b.txt": "3", "m/a.txt": "4",
	}
	l := makeTree(t, files)
	r := t.TempDir()

	first, _ := Diff(l, r, Options{})
	for i := 0; i < 10; i++ {
		cs, _ := Diff(l, r, Options{})
		if len(cs) != len(first) {
			t.Fatalf("条数变了: %d vs %d", len(cs), len(first))
		}
		for j := range cs {
			if cs[j].Rel != first[j].Rel {
				t.Fatalf("顺序不稳定: 第 %d 个 %q vs %q", j, cs[j].Rel, first[j].Rel)
			}
		}
	}
}

func TestEmptyFileHash(t *testing.T) {
	l := makeTree(t, map[string]string{"empty.txt": ""})
	r := makeTree(t, map[string]string{"empty.txt": ""})

	cs, _ := Diff(l, r, Options{ByHash: true})
	if c := find(cs, "empty.txt"); c == nil || c.Kind != Same {
		t.Errorf("两个空文件该判成相同: %+v", c)
	}
}

func TestKindString(t *testing.T) {
	for _, k := range []Kind{OnlyLeft, OnlyRight, Differ, Same} {
		if k.String() == "" {
			t.Errorf("Kind %d 没有中文描述", k)
		}
	}
}
