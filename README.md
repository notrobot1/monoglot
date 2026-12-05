# monoglot

**monoglot** — Go-библиотека, которая переводит исходный код с 45 языков в один
и тот же псевдокод. Код разбирается в настоящее синтаксическое дерево
(tree-sitter или собственный парсер), сводится к маленькому общему IR и
печатается одинаковыми ключевыми словами для всех языков.

Одна и та же функция на Go, Python, C#, C++, Java, Kotlin, JavaScript, TypeScript,
Ruby, Swift, Lua, Dart, Julia, R, PHP, PowerShell, Apex и VB.NET даёт **побайтово одинаковый** результат (это проверяет тест
`TestSameAcrossLanguages`):

```
FUN FUNC_NAME ARG VAR_NAME ARG VAR_NAME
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
END
```

## Установка

```bash
go get github.com/notrobot1/monoglot
```

Нужен включённый cgo и C-компилятор (gcc или clang): грамматики tree-sitter
написаны на C. Первая сборка со всеми языками занимает несколько минут, потому
что компилируются большие `parser.c` (COBOL, SQL, Elixir). Дальше работает кэш Go.

## Использование

```go
package main

import (
	"fmt"
	"log"

	"github.com/notrobot1/monoglot"
)

func main() {
	src := []byte(`func loadFunctions(db *DB) int {
	rows := db.Exec("SELECT 1")
	return len(rows)
}`)

	// Язык определяется по имени файла (расширение, имя файла или shebang).
	out, err := monoglot.Convert("main.go", src)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(out)
	// FUN FUNC_NAME ARG VAR_NAME
	//   VAR_INIT VAR_NAME = CALL CALL_NAME(STR)
	//   RETURN CALL CALL_NAME(VAR_NAME)
	// END

	// Необязательные параметры возвращают оригинальные имена.
	out, _ = monoglot.Convert("main.go", src,
		monoglot.WithFuncNames(), // FUN loadFunctions
		monoglot.WithCallNames(), // CALL dbExec
		monoglot.WithVarNames(),  // rows, db
	)
	fmt.Print(out)
	// FUN loadFunctions ARG db
	//   VAR_INIT rows = CALL dbExec(STR)
	//   RETURN CALL len(rows)
	// END
}
```

Обход датасета с пропуском файлов неизвестных языков:

```go
filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
	if err != nil || d.IsDir() {
		return err
	}
	out, err := monoglot.ConvertFile(path)
	if errors.Is(err, monoglot.ErrUnknownLanguage) {
		return nil // .txt, .png, Makefile ... — пропускаем
	}
	if err != nil {
		return err
	}
	return os.WriteFile(path+".pseudo", []byte(out), 0o644)
})
```

Вырезанные из файла фрагменты (метод с исходным отступом, без `<?php`, без
окружающего класса, или просто несколько операторов) тоже поддерживаются: если
фрагмент не разбирается сам по себе, он временно оборачивается в класс или
функцию-заглушку, а обёртка удаляется из результата.

```go
out, _ := monoglot.Convert("ApplicationUser.php", []byte(`    public function setUser(User $user): void
    {
        $this->container->set('user', $user);
    }`), monoglot.WithAllNames())
// FUN setUser ARG user
//   CALL containerSet(STR, user)
// END
```

Определить язык заранее можно через `monoglot.Detect(path)`: для неизвестного файла она вернёт `""`.
Файлы `.h` по умолчанию считаются C, но если в них есть `template <`, `namespace`,
`class X {` или `public:`, они уходят в C++.

Другие функции:

```go
monoglot.ConvertFile("path/to/file.py")              // прочитать файл и сконвертировать
monoglot.ConvertLang("csharp", src)                  // язык указан явно (имя или алиас: "c#", "cs")
monoglot.Detect("view.blade.php")                    // "blade"
monoglot.Languages()                                 // список поддерживаемых языков
m, _ := monoglot.Parse("a.rs", src)                  // IR (*core.Module), если нужно обходить дерево самому
```

### Параметры

По умолчанию всё анонимизируется. Каждый параметр включает оригиналы для своей категории:

| Параметр | Что возвращает | Пример |
|---|---|---|
| `WithVarNames()` | имена переменных, параметров, полей | `VAR_NAME` → `rows` |
| `WithFuncNames()` | имена объявленных функций и методов | `FUN FUNC_NAME` → `FUN loadFunctions` |
| `WithCallNames()` | имена вызываемых функций; метод склеивается с объектом | `CALL CALL_NAME` → `CALL dbExec` |
| `WithTypeNames()` | имена классов, структур, типов | `CLASS TYPE_NAME` → `CLASS User` |
| `WithLiterals()` | значения чисел и строк | `NUM`, `STR` → `42`, `"q"` |
| `WithAllNames()` | все четыре категории имён сразу | |
| `WithNumbering()` | нумерованные плейсхолдеры, чтобы виден был поток данных | `VAR_1`, `VAR_2`, `FUNC_1` |
| `WithIndent(s)` | единица отступа (по умолчанию два пробела) | |

Параметры можно передать и структурой: `monoglot.WithOptions(monoglot.Options{KeepVarNames: true})`.

### Токенизация для обучения моделей

`monoglot.Tokenize` (пакет `token`) превращает псевдокод в массив токенов:

```go
pseudo, _ := monoglot.Convert("users.py", src, monoglot.WithAllNames())
tokens := monoglot.Tokenize(pseudo)
// ["FUN" "load" "user" "ARG" "db" "ARG" "limit" "NEWLINE"
//  "RETURN" "CALL" "db" "queri" "(" "limit" ")" "NEWLINE" "END" "NEWLINE"]

tokens, err := monoglot.ConvertTokens("main.go", src) // Convert + Tokenize одной функцией
```

Правила:

- Ключевые слова (`FUN`, `IF`, `VAR_INIT`, …), плейсхолдеры (`VAR_NAME`, `FUNC_1`, …),
  `NUM`, `STR` и каждый оператор или знак (`(`, `)`, `=`, `,`, `.`, `==`, `=>`, …) —
  отдельные токены.
- Реальные имена (если псевдокод получен с `WithVarNames` и другими опциями)
  делятся на подслова (`loadUsers`, `load_users`, `load-users` → `load` `users`;
  `HTTPServer` → `http` `server`), приводятся к нижнему регистру и стеммятся
  Snowball-стеммером ([kljensen/snowball](https://github.com/kljensen/snowball)):
  английским для латиницы и русским для кириллицы. В итоге `users`/`user` → `user`,
  `loading`/`loaded` → `load`, `телефоны`/`телефония` → `телефон`.
- Конец каждой строки псевдокода — токен `NEWLINE` (граница оператора).
- В строках с `QUERY` ключевыми словами считаются слова SQL; слово после `BLOCK` —
  вид блока (`RESOURCE`, `SECTION`).

Опции (`token.With…`): `WithoutStemming`, `WithoutSplitting` (имя одним токеном),
`WithCase`, `WithoutNewlines`, `WithIndentTokens` (`INDENT`/`DEDENT`),
`WithIdentMarkers` (подслова одного имени между `<ID>` и `</ID>`),
`WithStringWords` (слова строковых литералов между `"`), `WithNumbers`
(сохранять числа вместо `NUM`). Числа и строки попадают в токены только если
псевдокод сделан с `WithLiterals`.

Учтите: стемминг сливает близкие имена (`rows` и `row` дают один токен `row`), а
реальное имя, совпадающее с ключевым словом псевдокода (переменная `END`),
не отличить от ключевого слова.

### CLI

```bash
go install github.com/notrobot1/monoglot/cmd/monoglot@latest

monoglot main.go                       # анонимизированный псевдокод
monoglot -funcs -calls -vars main.go   # с оригинальными именами
monoglot -names -literals *.py         # все имена и литералы
monoglot -numbered lib.rs              # VAR_1, VAR_2, ...
monoglot -lang sql < dump.sql          # язык явно, чтение из stdin
monoglot -tree file.ex                 # сырое дерево tree-sitter (для отладки)
monoglot -tokens -names main.go        # токены (JSON-массив) для обучения моделей
monoglot -list                         # список языков
```

## Формат псевдокода

| Конструкция | Псевдокод |
|---|---|
| функция, метод, процедура, параграф COBOL, keyword Robot | `FUN name ARG a ARG b` … `END` |
| класс, структура, интерфейс, trait, контракт, record, enum, `CREATE TABLE` | `CLASS name` … `END`, поля `FIELD x` |
| объявление переменной (`:=`, `let`, `var`, `Dim`, первое присваивание в динамических языках) | `VAR_INIT x = expr` |
| присваивание; `x += 1` и `x++` разворачиваются | `ASSIGN x = x + NUM` |
| вызов функции или метода (`db.exec(...)` → `dbExec`) | `CALL name(args)` |
| конструктор (`new T()`, `T{}`, `#rec{}`) | `NEW T(args)` |
| условие (`elif`, `else if`, `ElseIf`, `cond`) | `IF c` / `ELIF c` / `ELSE` / `END` |
| `switch` / `match` / `case` / `Select Case` / `EVALUATE` | `SWITCH x` / `CASE v` / `DEFAULT` / `END` |
| for-each, `range`, `dolist`, `List.iter (fun …)`, `xs.forEach(x => …)` | `FOR x IN xs` … `END` |
| счётный цикл (`do i=1,n`, `For i = 1 To n`) | `FOR i IN a .. b` |
| C-style `for(init; cond; post)` | `VAR_INIT …` + `WHILE cond` … `post` … `END` |
| `while`, `until`, `repeat`, `loop` | `WHILE cond` … `END` (`DO` … `WHILE c` для post-условия) |
| `return`, неявный возврат последнего выражения (Rust, Elixir, Erlang, Lisp, OCaml) | `RETURN x` |
| `break` / `continue` / `throw` / `raise` | `BREAK` / `CONTINUE` / `THROW x` |
| `try`/`catch`/`finally` | `TRY` / `CATCH e` / `FINALLY` / `END` |
| импорт | `IMPORT MODULE_NAME` |
| вывод шаблона (`{{ x }}`, `@x`, `world << x`) | `OUTPUT x` |
| конфиги (JSON, YAML, Terraform, .sln, .dfm) | `VAR_INIT key = value`, `BLOCK kind … END` |
| SQL | `QUERY SELECT … FROM … WHERE …` |
| лямбда, блок Ruby, анонимный класс Java | `LAMBDA(x) => expr` или отдельный блок `LAMBDA ARG x … END` |
| JSX `<li key={a}>{b}</li>` | `NEW li(a, b)` (как `createElement`) |

Операторы нормализуются: `&&`/`and`/`AndAlso`/`.and.`/`-and` → `AND`,
`===`/`=:=`/`-eq`/`.eq.` → `==`, `<>`/`~=`/`/=`/`=/=` → `!=`, конкатенация
(`.` в PHP, `&` в VB, `<>` в Elixir) → `+`. Вложенные бинарные выражения берутся
в скобки. `this`/`self`/`Me`/`src` убираются из цепочек: `self.x` → `x`.
Комментарии и пустые операторы отбрасываются.

## Поддерживаемые языки

Каждый язык живёт в своей папке `lang/<имя>`.

| Язык | Пакет | Расширения | Разбор |
|---|---|---|---|
| C | `lang/c` | .c .h .inc | tree-sitter-c (макросы EDK2/Win32 вроде `IN`, `OUT`, `EFIAPI` убираются перед разбором) |
| C++ | `lang/cpp` | .cpp .cc .cxx .hpp .hh .ino .cu (+ `.h` с кодом C++) | tree-sitter-cpp |
| Go | `lang/golang` | .go | tree-sitter-go |
| Java | `lang/java` | .java | tree-sitter-java |
| Kotlin | `lang/kotlin` | .kt .kts | tree-sitter-kotlin |
| Scala | `lang/scala` | .scala .sc .sbt | tree-sitter-scala |
| Swift | `lang/swift` | .swift | tree-sitter-swift |
| JavaScript / JSX | `lang/javascript` | .js .mjs .cjs .jsx | tree-sitter-javascript |
| TypeScript | `lang/typescript` | .ts .mts .cts | tree-sitter-typescript |
| TSX | `lang/tsx` | .tsx | tree-sitter-typescript (tsx) |
| Ruby | `lang/ruby` | .rb .rake .gemspec, Gemfile, Rakefile | tree-sitter-ruby |
| Lua | `lang/lua` | .lua | tree-sitter-lua |
| Python | `lang/python` | .py .pyw .pyi | tree-sitter-python |
| Rust | `lang/rust` | .rs | tree-sitter-rust |
| C# | `lang/csharp` | .cs .csx | tree-sitter-c-sharp |
| Razor / Blazor | `lang/razor` | .cshtml .razor | понижение в C# + tree-sitter-c-sharp |
| VB.NET | `lang/vbnet` | .vb .vbs .bas | собственный парсер |
| Apex (Salesforce) | `lang/apex` | .cls .trigger .apex | tree-sitter-sfapex |
| Objective-C | `lang/objc` | .m .mm | tree-sitter-objc |
| Dart | `lang/dart` | .dart | tree-sitter-dart |
| Julia | `lang/julia` | .jl | tree-sitter-julia |
| R | `lang/r` | .r .R | tree-sitter-r |
| OCaml | `lang/ocaml` | .ml .mli | tree-sitter-ocaml |
| Elixir | `lang/elixir` | .ex .exs | tree-sitter-elixir |
| Erlang | `lang/erlang` | .erl .hrl | tree-sitter-erlang |
| Common Lisp | `lang/commonlisp` | .lisp .lsp .cl .asd | tree-sitter-commonlisp |
| Zig | `lang/zig` | .zig | tree-sitter-zig |
| Solidity | `lang/solidity` | .sol | tree-sitter-solidity |
| Fortran | `lang/fortran` | .f .f90 .f95 .f03 .f08 … | tree-sitter-fortran |
| COBOL | `lang/cobol` | .cob .cbl .cpy | tree-sitter-cobol + восстановление вложенности |
| Pascal / Delphi | `lang/pascal` | .pas .pp .dpr .lpr | tree-sitter-pascal |
| Delphi / Lazarus формы | `lang/pascalforms` | .dfm .lfm .fmx | собственный парсер |
| Verilog / SystemVerilog | `lang/verilog` | .v .vh .sv .svh | tree-sitter-verilog |
| Bash / sh / zsh | `lang/bash` | .sh .bash .zsh + shebang | tree-sitter-bash |
| PowerShell | `lang/powershell` | .ps1 .psm1 .psd1 | tree-sitter-powershell |
| DM (BYOND) | `lang/dm` | .dm .dme | собственный парсер |
| PHP | `lang/php` | .php .phtml | tree-sitter-php |
| Laravel Blade | `lang/blade` | .blade.php | tree-sitter-blade + PHP для вставок |
| SQL | `lang/sql` | .sql .ddl .pgsql | tree-sitter-sql |
| Terraform / HCL | `lang/terraform` | .tf .tfvars .hcl | tree-sitter-hcl |
| JSON | `lang/jsonconfig` | .json .jsonc .json5 | tree-sitter-json |
| YAML | `lang/yamlconfig` | .yaml .yml | tree-sitter-yaml |
| Markdown | `lang/markdown` | .md .markdown | tree-sitter-markdown; код в ```lang-блоках конвертируется своим языком |
| Robot Framework | `lang/robot` | .robot .resource | tree-sitter-robot |
| Visual Studio solution | `lang/sln` | .sln | собственный парсер |

### Только нужные языки

Корневой пакет `monoglot` импортирует `lang/all`, то есть все языки сразу. Чтобы
собирать меньше C-кода, используйте `core` и импортируйте только нужные пакеты:

```go
import (
	"github.com/notrobot1/monoglot/core"
	_ "github.com/notrobot1/monoglot/lang/golang"
	_ "github.com/notrobot1/monoglot/lang/python"
)

m, err := core.ParseAs("python", src)            // или core.Detect(filename, src)
out := core.Render(m, core.WithFuncNames())
```

## Устройство

```
core/              IR (ir.go), рендер и анонимизация (render.go), параметры,
                   реестр и определение языка, общие проходы нормализации
                   (первое присваивание → VAR_INIT, forEach(lambda) → FOR,
                   switch по true/false → IF)
tsconv/            общий конвертер tree-sitter → IR: понимает типовые имена узлов
                   и полей (name, parameters, body, condition, left, right …)
lang/<язык>/       регистрация языка и хуки, перекрывающие только особенности его грамматики
internal/grammars/ встроенные C-исходники грамматик, у которых нет рабочих Go-биндингов
internal/textparse/ Pratt-парсер выражений для собственных парсеров (VB.NET, DM, Robot)
internal/cfg/      общее отображение конфигурационных данных (JSON, YAML)
token/             токенизатор псевдокода для обучения моделей
cmd/monoglot/      CLI
testdata/          одна и та же программа на каждом языке + эталонный вывод
```

### Как добавить язык

Подробная инструкция с концепцией, справочником API, чек-листом файлов и
известными подводными камнями лежит в [lang/README.md](lang/README.md). Кратко:

1. Создайте `lang/<имя>/<имя>.go` с `tsconv.Spec` (грамматика + хуки) и
   вызовите `core.Register` в `init()`. Для формата без tree-sitter-грамматики
   передайте `core.ParserFunc`, который строит `*core.Module`.
2. Добавьте импорт в `lang/all/all.go`.
3. Посмотрите на дерево через `monoglot -tree file.ext` и напишите хуки только
   для узлов, которые общий конвертер понял неверно.
4. Положите пример в `testdata/samples/` и запустите `go test . -update`.

## Тесты

```bash
go test ./...             # golden-тесты, кросс-языковой тест, параметры, определение языка
go test . -update         # перегенерировать testdata/golden
```

Библиотека проверена прогоном по нескольким тысячам реальных файлов
(стандартная библиотека Go и Python, исходники и примеры грамматик): ни одной
ошибки или паники. Доля выражений, оставшихся `EXPR` (форма не распознана),
составляет 0–4% в зависимости от языка.

## Ограничения

- Псевдокод нормализует синтаксис, а не семантику. Идиомы, которых нет в другом
  языке (pattern matching, макросы, генераторы), сводятся к ближайшей общей форме
  или к `CALL`/`EXPR`.
- В Fortran `a(i)` считается индексом, только если `a` объявлена переменной в том же файле.
- Razor понижается в C# эвристически: многострочная разметка внутри
  `@{ … }` распознаётся по балансу тегов.
- В репозитории лежат C-исходники грамматик (~145 МБ, крупнейший `parser.c`
  у SQL — 47 МБ). Файлы меньше 100 МБ, поэтому GitHub их принимает.

## Лицензии сторонних грамматик

Грамматики в `internal/grammars/*` распространяются под своими лицензиями (MIT),
файл `LICENSE` лежит рядом с каждой. Остальные подключаются как Go-модули.
