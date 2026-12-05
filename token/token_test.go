package token

import (
	"reflect"
	"strings"
	"testing"
)

func TestSubwords(t *testing.T) {
	for in, want := range map[string]string{
		"loadUsers":             "load Users",
		"HTTPServerError":       "HTTP Server Error",
		"db_exec":               "db exec",
		"load-users":            "load users",
		"utf8Decode":            "utf 8 Decode",
		"EFI_INVALID_PARAMETER": "EFI INVALID PARAMETER",
		"getRDBRepository":      "get RDB Repository",
		"x":                     "x",
		"загрузитьПользователей": "загрузить Пользователей",
	} {
		if got := strings.Join(Subwords(in), " "); got != want {
			t.Errorf("Subwords(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStem(t *testing.T) {
	for in, want := range map[string]string{
		"telephones": "telephon", "telephony": "telephoni", "users": "user", "loading": "load",
		"телефоны": "телефон", "телефония": "телефон", "42": "42", "db": "db",
	} {
		if got := Stem(in); got != want {
			t.Errorf("Stem(%q) = %q, want %q", in, got, want)
		}
	}
}

func eq(t *testing.T, got []string, want string) {
	t.Helper()
	if strings.Join(got, " ") != want {
		t.Errorf("\ngot  %q\nwant %q", strings.Join(got, " "), want)
	}
}

func TestTokenizeAnonymised(t *testing.T) {
	src := "FUN FUNC_NAME ARG VAR_NAME\n  VAR_INIT VAR_NAME = CALL CALL_NAME(STR, VAR_NAME[NUM])\n  IF VAR_NAME != NIL AND (VAR_NAME <= -NUM)\n    RETURN LAMBDA(VAR_NAME) => VAR_NAME ?? NUM\n  END\nEND\n"
	eq(t, Tokenize(src), "FUN FUNC_NAME ARG VAR_NAME NEWLINE "+
		"VAR_INIT VAR_NAME = CALL CALL_NAME ( STR , VAR_NAME [ NUM ] ) NEWLINE "+
		"IF VAR_NAME != NIL AND ( VAR_NAME <= - NUM ) NEWLINE "+
		"RETURN LAMBDA ( VAR_NAME ) => VAR_NAME ?? NUM NEWLINE END NEWLINE END NEWLINE")
}

func TestTokenizeNames(t *testing.T) {
	src := `FUN loadUsers ARG db_conn ARG maxItems
  VAR_INIT activeUsers = CALL dbQuery("SELECT users", 10)
  IF user.isActive? AND load-users
  CALL телефонныеНомера(VAR_1, FUNC_2)
END`
	eq(t, Tokenize(src), "FUN load user ARG db conn ARG max item NEWLINE "+
		"VAR_INIT activ user = CALL db queri ( STR , NUM ) NEWLINE "+
		"IF user . is activ AND load user NEWLINE "+
		"CALL телефон номер ( VAR_1 , FUNC_2 ) NEWLINE END NEWLINE")
}

func TestOptions(t *testing.T) {
	src := "FUN loadUsers\n  CALL f(\"Hello users\", 42)\nEND"
	eq(t, Tokenize(src, WithoutNewlines(), WithIdentMarkers()),
		"FUN <ID> load user </ID> CALL <ID> f </ID> ( STR , NUM ) END")
	eq(t, Tokenize(src, WithoutNewlines(), WithoutStemming(), WithStringWords(), WithNumbers()),
		`FUN load users CALL f ( " hello users " , 42 ) END`)
	eq(t, Tokenize(src, WithoutNewlines(), WithoutSplitting()),
		"FUN loadus CALL f ( STR , NUM ) END")
	eq(t, Tokenize(src, WithIndentTokens(), WithoutNewlines()),
		"FUN load user INDENT CALL f ( STR , NUM ) DEDENT END")
}

func TestQueryAndBlock(t *testing.T) {
	src := "QUERY SELECT VAR_NAME FROM TYPE_NAME WHERE VAR_NAME == NUM\nBLOCK RESOURCE STR STR\n  VAR_INIT instanceType = STR\nEND"
	got := Tokenize(src, WithoutNewlines())
	want := strings.Fields("QUERY SELECT VAR_NAME FROM TYPE_NAME WHERE VAR_NAME == NUM BLOCK RESOURCE STR STR VAR_INIT instanc type = STR END")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}
