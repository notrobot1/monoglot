package monoglot_test

import (
	"fmt"

	"github.com/notrobot1/monoglot"
)

func Example() {
	src := []byte(`package main

func loadFunctions(db *DB, limit int) int {
	rows := db.Exec("SELECT 1", limit)
	if len(rows) > limit {
		return 0
	}
	return len(rows)
}
`)
	out, _ := monoglot.Convert("main.go", src)
	fmt.Print(out)
	// Output:
	// FUN FUNC_NAME ARG VAR_NAME ARG VAR_NAME
	//   VAR_INIT VAR_NAME = CALL CALL_NAME(STR, VAR_NAME)
	//   IF CALL CALL_NAME(VAR_NAME) > VAR_NAME
	//     RETURN NUM
	//   END
	//   RETURN CALL CALL_NAME(VAR_NAME)
	// END
}

func Example_options() {
	src := []byte("def load_users(db, limit):\n    rows = db.query(limit)\n    return rows\n")
	out, _ := monoglot.Convert("users.py", src,
		monoglot.WithFuncNames(), // FUN load_users
		monoglot.WithCallNames(), // CALL dbQuery
		monoglot.WithVarNames(),  // db, limit, rows
	)
	fmt.Print(out)
	// Output:
	// FUN load_users ARG db ARG limit
	//   VAR_INIT rows = CALL dbQuery(limit)
	//   RETURN rows
	// END
}

func Example_numbered() {
	src := []byte("function f($a, $b) { $c = $a + $b; return g($c); }")
	out, _ := monoglot.ConvertLang("php", append([]byte("<?php\n"), src...), monoglot.WithNumbering())
	fmt.Print(out)
	// Output:
	// FUN FUNC_1 ARG VAR_1 ARG VAR_2
	//   VAR_INIT VAR_3 = VAR_1 + VAR_2
	//   RETURN CALL CALL_1(VAR_3)
	// END
}

func ExampleTokenize() {
	src := []byte("def load_users(db, limit):\n    return db.query(limit)\n")
	pseudo, _ := monoglot.Convert("users.py", src, monoglot.WithAllNames())
	fmt.Printf("%q\n", monoglot.Tokenize(pseudo))
	// Output:
	// ["FUN" "load" "user" "ARG" "db" "ARG" "limit" "NEWLINE" "RETURN" "CALL" "db" "queri" "(" "limit" ")" "NEWLINE" "END" "NEWLINE"]
}
