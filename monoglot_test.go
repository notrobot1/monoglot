package monoglot_test

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/notrobot1/monoglot"
)

var update = flag.Bool("update", false, "rewrite testdata/golden")

// TestGolden converts every sample and compares it with the stored output.
func TestGolden(t *testing.T) {
	files, _ := filepath.Glob("testdata/samples/*")
	if len(files) == 0 {
		t.Fatal("no samples")
	}
	for _, f := range files {
		f := f
		t.Run(filepath.Base(f), func(t *testing.T) {
			got, err := monoglot.ConvertFile(f)
			if err != nil {
				t.Fatal(err)
			}
			golden := filepath.Join("testdata", "golden", filepath.Base(f)+".txt")
			if *update {
				os.MkdirAll(filepath.Dir(golden), 0o755)
				os.WriteFile(golden, []byte(got), 0o644)
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("missing golden file (run go test -update): %v", err)
			}
			if got != string(want) {
				t.Errorf("output differs\n--- got ---\n%s\n--- want ---\n%s", got, want)
			}
		})
	}
}

// canonical is the pseudocode every language must produce for the
// loadUsers function of its sample.
const canonical = `FUN FUNC_NAME ARG VAR_NAME ARG VAR_NAME
  VAR_INIT VAR_NAME = CALL CALL_NAME(STR, VAR_NAME)
  VAR_INIT VAR_NAME = NUM
  FOR VAR_NAME IN VAR_NAME
    IF VAR_NAME.VAR_NAME AND (VAR_NAME < VAR_NAME)
      ASSIGN VAR_NAME = VAR_NAME + NUM
      CALL CALL_NAME(VAR_NAME.VAR_NAME)
    ELSE
      CONTINUE
    END
  END
  RETURN VAR_NAME
END`

// funBlock extracts the two-parameter function that contains a loop, dedented.
func funBlock(out string) string {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		t := strings.TrimLeft(l, " ")
		if !strings.HasPrefix(t, "FUN FUNC_NAME ARG VAR_NAME ARG VAR_NAME") {
			continue
		}
		ind := len(l) - len(t)
		var b []string
		for _, x := range lines[i:] {
			if len(x) < ind {
				break
			}
			b = append(b, x[ind:])
			if x == l[:ind]+"END" {
				break
			}
		}
		if blk := strings.Join(b, "\n"); strings.Contains(blk, "FOR ") {
			return blk
		}
	}
	return ""
}

// TestSameAcrossLanguages is the point of the library: the same algorithm
// written in different languages gives byte-identical pseudocode.
func TestSameAcrossLanguages(t *testing.T) {
	for _, f := range []string{
		"sample.go", "sample.py", "sample.cs", "sample.dart", "sample.jl", "sample.R",
		"sample.php", "sample.ps1", "sample.cls", "sample.vb", "sample.cpp",
		"sample.java", "sample.kt", "sample.js", "sample.ts", "sample.rb", "sample.swift", "sample.lua",
	} {
		out, err := monoglot.ConvertFile(filepath.Join("testdata", "samples", f))
		if err != nil {
			t.Fatal(f, err)
		}
		if got := funBlock(out); got != canonical {
			t.Errorf("%s:\n%s", f, got)
		}
	}
}

func TestOptions(t *testing.T) {
	src := []byte("package p\nfunc loadFunctions(db *DB) {\n\trows := db.Exec(\"q\", 42)\n\t_ = rows\n}\n")
	cases := []struct {
		opts []monoglot.Option
		want string
	}{
		{nil, "FUN FUNC_NAME ARG VAR_NAME\n  VAR_INIT VAR_NAME = CALL CALL_NAME(STR, NUM)\n"},
		{[]monoglot.Option{monoglot.WithFuncNames()}, "FUN loadFunctions ARG VAR_NAME\n"},
		{[]monoglot.Option{monoglot.WithCallNames()}, "CALL dbExec(STR, NUM)"},
		{[]monoglot.Option{monoglot.WithVarNames(), monoglot.WithLiterals()}, "VAR_INIT rows = CALL CALL_NAME(\"q\", 42)"},
		{[]monoglot.Option{monoglot.WithNumbering()}, "FUN FUNC_1 ARG VAR_1\n  VAR_INIT VAR_2 = CALL CALL_1(STR, NUM)"},
	}
	for _, c := range cases {
		got, err := monoglot.Convert("x.go", src, c.opts...)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("want %q in\n%s", c.want, got)
		}
	}
}

func TestDetect(t *testing.T) {
	for name, want := range map[string]string{
		"a.go": "go", "view.blade.php": "blade", "index.php": "php", "x.cshtml": "razor",
		"Form1.dfm": "pascalforms", "App.sln": "sln", "main.tf": "terraform", "a.yml": "yaml",
		"lib.f90": "fortran", "PROG.CBL": "cobol", "s.ps1": "powershell", "a.unknown": "",
		"FatLiteAccess.c": "c", "Fat.h": "c", "x.cpp": "cpp", "x.hpp": "cpp", "y.m": "objc",
	} {
		if got := monoglot.Detect(name); got != want {
			t.Errorf("Detect(%q) = %q, want %q", name, got, want)
		}
	}
	if _, err := monoglot.Convert("a.unknown", nil); !errors.Is(err, monoglot.ErrUnknownLanguage) {
		t.Errorf("want ErrUnknownLanguage, got %v", err)
	}
	if got, _ := monoglot.Convert("script", []byte("#!/usr/bin/env python3\nx = f(1)\n")); !strings.Contains(got, "VAR_INIT VAR_NAME = CALL CALL_NAME(NUM)") {
		t.Errorf("shebang detection failed: %q", got)
	}
}

// TestSnippets: methods cut out of a class (with their original indentation,
// without <?php, without the enclosing class) must still convert.
func TestSnippets(t *testing.T) {
	want := "FUN load ARG db ARG limit\n  VAR_INIT rows = CALL dbQuery(STR, limit)\n"
	for name, src := range map[string]string{
		"a.php":  "    public function load($db, $limit)\n    {\n        $rows = $db->query('x', $limit);\n        return $rows;\n    }\n",
		"a.cs":   "        public int load(Db db, int limit)\n        {\n            var rows = db.Query(\"x\", limit);\n            return rows;\n        }\n",
		"a.cls":  "    public Integer load(Db db, Integer limit) {\n        List<Row> rows = db.query('x', limit);\n        return rows.size();\n    }\n",
		"a.m":    "- (int)load:(Db *)db limit:(int)limit {\n    NSArray *rows = [db query:@\"x\" limit:limit];\n    return rows.count;\n}\n",
		"a.ps1":  "    [int] load($db, $limit) {\n        $rows = $db.Query(\"x\", $limit)\n        return $rows\n    }\n",
		"a.py":   "    def load(self, db, limit):\n        rows = db.query('x', limit)\n        return rows\n",
		"a.rs":   "    pub fn load(&self, db: &Db, limit: i32) -> usize {\n        let rows = db.query(\"x\", limit);\n        rows\n    }\n",
		"a.cpp":  "    int load(Db* db, int limit) {\n        auto rows = db->query(\"x\", limit);\n        return rows;\n    }\n",
		"a.dart": "  int load(Db db, int limit) {\n    var rows = db.query('x', limit);\n    return rows;\n  }\n",
		"a.sol":  "    function load(Db db, uint limit) public returns (uint) {\n        uint rows = db.query(\"x\", limit);\n        return rows;\n    }\n",
	} {
		got, err := monoglot.Convert(name, []byte(src), monoglot.WithAllNames())
		if err != nil {
			t.Fatal(name, err)
		}
		got = strings.ReplaceAll(got, "dbquery", "dbQuery")
		if !strings.HasPrefix(got, want) {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}
