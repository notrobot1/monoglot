# Как устроены языки и как добавить новый

Этот документ для разработчика, который добавляет язык или чинит существующий.
Пользовательская документация лежит в корневом [README](../README.md).

## 1. Общая концепция

Каждый файл проходит один и тот же конвейер:

```
исходный код
   │  core.Detect(filename, src)     — выбор языка по расширению, имени файла, shebang, Refine
   ▼
Parser.Parse(src)                    — фронтенд языка (lang/<имя>)
   │    ├─ tree-sitter: tsconv.Spec  → синтаксическое дерево → общий конвертер + хуки языка
   │    └─ свой парсер: core.ParserFunc (VB.NET, DM, .sln, .dfm, Razor)
   ▼
*core.Module                         — IR: общий для всех языков набор узлов (core/ir.go)
   │  общие проходы нормализации (core/lower.go, core/promote.go)
   ▼
core.Render(m, opts...)              — единственное место, где появляется текст псевдокода
   ▼                                   и где работает анонимизация (VAR_NAME, FUNC_NAME, ...)
псевдокод
```

Главное правило: **фронтенд языка ничего не печатает и ничего не анонимизирует**.
Он только строит IR из реального синтаксического дерева. Формат вывода и
анонимизация живут в `core/render.go`, поэтому все языки выглядят одинаково.

### IR (core/ir.go)

Операторы:

| Узел | Псевдокод |
|---|---|
| `Func{Name, Params, Body}` | `FUN` |
| `Class{Name, Body}` | `CLASS` |
| `Field{Name}` | `FIELD` |
| `VarInit{Names, Value}` | `VAR_INIT` |
| `Assign{Targets, Value}` | `ASSIGN` |
| `ExprStmt{X}` | `CALL …`, если X — вызов, иначе `EXPR …` |
| `If{Branches, Else}` | `IF` / `ELIF` / `ELSE` |
| `Switch{Subject, Cases, Default, HasDef}` | `SWITCH` / `CASE` / `DEFAULT` |
| `For{Vars, Iter, Body}` | `FOR x IN xs` |
| `While{Cond, Body, Do}` | `WHILE` / `DO … WHILE` |
| `Return`, `Break`, `Continue`, `Throw` | `RETURN`, `BREAK`, `CONTINUE`, `THROW` |
| `Try{Body, Catches, Finally}` | `TRY` / `CATCH` / `FINALLY` |
| `Import{Name}` | `IMPORT` |
| `Output{X}` | вывод шаблонов: `OUTPUT` |
| `Keyword{Word, X}` | однословные операторы: `DEFER`, `SPAWN`, `YIELD`, `ASSERT`, `GOTO`, `STOP` |
| `Block{Kind, Name, Labels, Body}` | именованные секции конфигов и разметки: `BLOCK RESOURCE STR STR` |
| `Query{Verb, Clauses}` | SQL: `QUERY SELECT …` |

Выражения: `Ident{Name, Role}`, `Lit{Kind, Value}`, `Binary`, `Unary`,
`Call{Name []string, Recv, Args, New}`, `Member`, `Index`, `List`, `Map`, `Lambda`,
`Ternary`, `Self`, `Opaque`.

`Role` у `Ident` определяет, какой плейсхолдер получит имя: `RoleVar` → `VAR_NAME`,
`RoleFunc` → `FUNC_NAME`, `RoleCall` → `CALL_NAME`, `RoleType` → `TYPE_NAME`,
`RoleModule` → `MODULE_NAME`. `Opaque` печатается как `EXPR`: так выглядит
нераспознанное выражение. Чем его меньше, тем лучше поддержан язык.

### Соглашения, которые должен соблюдать каждый язык

Это то, что делает вывод одинаковым. Новый язык обязан приводить свои конструкции
к этим формам:

| Конструкция в языке | Во что превращать |
|---|---|
| функция, метод, процедура, конструктор | `Func`; параметры — только имена, без типов и значений по умолчанию; `self`/`this`-параметр отбрасывается |
| класс, struct, interface, trait, record, enum, contract | `Class`; поля без инициализатора — `Field` |
| модуль или пространство имён (namespace, package, `defmodule`, `module`) | **разворачивается**: содержимое на верхний уровень; `CLASS` только для типов |
| объявление переменной (`let`, `var`, `:=`, `Dim`, `local`) | `VarInit` |
| присваивание; `+=`, `++` | `core.AssignOp` / `core.IncDec`, они разворачивают в `x = x + 1` |
| вызов метода `db.exec(x)` | `core.MakeCall(Member{db, exec}, args)`, рендер даст `CALL dbExec(x)`. Если получатель не цепочка имён (`f().g()`), `MakeCall` передаст его первым аргументом |
| `this.x`, `self.x`, `@x`, `$this->x` | `Member{Self{}, "x"}` (печатается как `x`) |
| конструктор `new T(a)`, `T{a}`, `T(a)` для case class | `Call{Name: ["T"], Args, New: true}` |
| for-each, `range`, `in` | `For` |
| счётный цикл `for i = a to b` | `For{Vars: [i], Iter: Binary{"..", a, b}}` |
| C-style `for (init; cond; post)` | `init` + `While{cond, body + post}` (это делает `Conv.For`) |
| неявный возврат последнего выражения | `Conv.TailBody` или `core.Tailify` |
| операторы | всегда через `core.NormOp` / `Conv.NormOp`; языковые особенности — в `Spec.Ops` (например `"..": "+"` в Lua) |
| комментарии, аннотации, директивы препроцессора, `package`-строки | отбрасываются |

## 2. Два вида фронтендов

### A. tree-sitter (основной путь)

Язык описывается структурой `tsconv.Spec` (tsconv/tsconv.go):

```go
var Spec = &tsconv.Spec{
	Name:     "kotlin",            // каноническое имя
	Language: grammar.Language,    // func() unsafe.Pointer из Go-биндингов грамматики
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr, Params: nil},
	Dynamic:  false,               // true: первое присваивание имени → VAR_INIT (Python, Ruby, PHP…)
	Ops:      nil,                 // map[string]string: особые операторы до NormOp
	Self:     nil,                 // имена «this» (по умолчанию this, self, me, base, super, $this, Me, src)
	Skip:     nil,                 // виды узлов, которые игнорировать целиком
	Prepare:  nil,                 // func([]byte) []byte: правка исходника до разбора (сохраняйте длину!)
	Post:     nil,                 // func(*core.Module): правка готового IR
	Wrappers: tsconv.ClassWrappers("class", "fun "+tsconv.SnippetFunc+"()"), // для вырезанных фрагментов
}
```

Общий конвертер `tsconv.Conv` знает типичные имена узлов и полей tree-sitter
(`function_declaration`, `if_statement`, поля `name`, `parameters`, `body`,
`condition`, `consequence`, `alternative`, `left`, `right`, `operator`,
`function`, `arguments`, …). Многие грамматики их соблюдают, поэтому Java,
JavaScript, TypeScript, C#, Apex заработали почти без хуков.

Хуки вызываются **до** общих правил для каждого узла:

```go
func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) {
	switch n.Kind() {
	case "my_weird_loop":
		return []core.Stmt{&core.For{...}}, true // true = «обработал»
	}
	return nil, false // false = пусть работают общие правила
}
```

`Expr`-хук работает так же. `Params`-хук нужен, только если список параметров
устроен необычно.

**Полезные методы `Conv`** (сигнатуры в tsconv/tsconv.go):

| Метод | Назначение |
|---|---|
| `Text(n)` | исходный текст узла |
| `F(n, "field", "alt"...)` | дочерний узел по имени поля (пробует несколько имён) |
| `FAll(n, "field")` | все дети с этим полем |
| `Kids(n)` | именованные дети без комментариев |
| `All(n)` | все дети, включая анонимные токены (`"+"`, `"else"`) |
| `KidOf(n, kinds...)`, `KidsOf`, `Find`, `FindAllKind` | поиск по видам (`KindIs`: точное совпадение, `~подстрока`, `^префикс`, `$суффикс`) |
| `Stmt(n)`, `Body(n)`, `BodyOf(nodes)` | рекурсивно в операторы (с вызовом хуков) |
| `Expr(n)`, `Exprs(nodes)` | рекурсивно в выражения |
| `ExprAsStmt(n)` | выражение как оператор: присваивание → `Assign`, `x++` → `Assign`, вызов → вызов, «голое» имя отбрасывается |
| `TailBody(nodes)` | тело, в котором последнее выражение — результат функции |
| `GenericStmt(n)`, `GenericExpr(n)` | общие правила, когда хук хочет обработать узел частично |
| `Func`, `Class`, `ClassBody`, `If`, `For`, `Switch`, `Try`, `Assign`, `VarDecl`, `Call`, `Member`, `BinaryExpr`, `UnaryExpr`, `Lambda`, `New`, `Ternary`, `MapExpr` | готовые конвертеры типичных конструкций; их можно звать из хука для узла другого вида |
| `Params(n)`, `PatternNames(n)`, `DeclName(n)`, `FirstIdentText(n)` | имена из списков параметров, шаблонов, деклараторов |
| `Op(n)`, `NormOp(op)` | оператор узла и его нормализация |
| `Ident(text)`, `Lit(n)` | имя (с распознаванием `true`/`null`/`self`) и литерал |
| `Callee(n)`, `Args(n)` | вызываемое выражение и аргументы |

Вспомогательное в `core`: `MakeCall`, `AssignOp`, `IncDec`, `Var`, `Num`, `Str`,
`Bool`, `Nil`, `ExprStmtOf`, `Tailify`, `Untail`, `IdentName`, `JoinName`.

**Общие проходы**, которые `tsconv.Spec.Parse` выполняет после конвертации:

1. Если исходник не разобрался чисто и заданы `Wrappers`, пробуются обёртки
   (класс-заглушка `__MonoglotSnippet`, функция `__MonoglotBody`). Принимается
   только обёртка, с которой разбор полностью чистый; потом она снимается (`tsconv.Unwrap`).
2. `core.LowerIteration`: `xs.forEach(fn)`, `List.iter fn xs`, `Enum.each(xs, fn)` → `For`.
3. `core.SimplifySwitch`: switch только по `true`/`false` → `If`.
4. `core.PromoteAssignments`, если `Dynamic: true`.
5. `Spec.Post`, если задан.

### B. Свой парсер

Если грамматики tree-sitter нет (или она непригодна), регистрируется
`core.ParserFunc`, который сам строит `*core.Module`. Примеры:

- `lang/vbnet` — построчный блочный парсер плюс `internal/textparse` для выражений;
- `lang/dm` — разбор по отступам;
- `lang/sln`, `lang/pascalforms` — простые форматы;
- `lang/razor` — **понижение** в другой язык: шаблон превращается в C#-программу
  и разбирается фронтендом C#, после чего обёртка снимается. Этот приём годится
  для любых шаблонизаторов: Blade так же разбирает PHP-вставки через `php.Fragment`.

`internal/textparse` даёт токенизатор и Pratt-парсер выражений, настраиваемый через
`textparse.Config`: регистронезависимые ключевые слова, словесные операторы (`AndAlso`),
`=` как сравнение, `&` как конкатенация, `a:b` как доступ к полю, переменные `${x}`.
`textparse.Lines`, `StripComment`, `SplitTop`, `IndexTop` и `Balanced` помогают
с построчным разбором.

## 3. Пошаговая инструкция: добавить язык

Ниже на примере условного языка `foo` с расширением `.foo`.

### Шаг 1. Найти грамматику

1. Ищем `tree-sitter-foo` на GitHub (часто в организациях `tree-sitter` и `tree-sitter-grammars`).
2. Проверяем, есть ли Go-модуль:
   ```bash
   curl -s https://proxy.golang.org/github.com/<owner>/tree-sitter-foo/@latest
   go get github.com/<owner>/tree-sitter-foo
   ls $(go env GOMODCACHE)/github.com/<owner>/tree-sitter-foo@*/bindings/go   # нужен binding.go
   ls $(go env GOMODCACHE)/github.com/<owner>/tree-sitter-foo@*/src/parser.c  # нужен parser.c
   ```
   В пути модуля заглавные буквы кодируются как `!x` (`!derek!stride`).
3. Если всё на месте, грамматика подключается как обычный Go-модуль.
4. Если чего-то нет, грамматику **встраиваем** в `internal/grammars/foo/`. Причины бывают такие:
   - нет `bindings/go`;
   - нет сгенерированного `parser.c` (бывает в модулях, где его генерируют при релизе);
   - `go.mod` объявляет чужой путь модуля;
   - тест биндинга импортирует несуществующий модуль, и падает `go mod tidy`.

   Как встраивать:
   ```bash
   mkdir -p internal/grammars/foo/src/tree_sitter
   cp <грамматика>/src/parser.c internal/grammars/foo/src/
   cp <грамматика>/src/scanner.c internal/grammars/foo/src/        # если есть
   cp <грамматика>/src/tree_sitter/*.h internal/grammars/foo/src/tree_sitter/
   cp <грамматика>/LICENSE internal/grammars/foo/
   grep -o "TSLanguage \*tree_sitter_[A-Za-z_]*(void)" internal/grammars/foo/src/parser.c | tail -1
   ```
   Если `parser.c` нет в Git и в Go-модуле, он почти всегда есть в npm-пакете:
   `npm pack tree-sitter-foo && tar xzf tree-sitter-foo-*.tgz` (так получены SQL и Swift).
   Затем создаём `internal/grammars/foo/binding.go` по образцу соседних:
   ```go
   package foo

   // #cgo CFLAGS: -std=c11 -fPIC -w -I${SRCDIR}/src
   // #include "src/parser.c"
   // #include "src/scanner.c"
   import "C"

   import "unsafe"

   func Language() unsafe.Pointer { return unsafe.Pointer(C.tree_sitter_foo()) }
   ```
   Строку со `scanner.c` убираем, если сканера нет. Файлы больше 100 МБ GitHub не
   примет. Крупнейший сейчас `sql/src/parser.c`, 47 МБ.
5. Если грамматики нет совсем, пишем свой парсер (раздел 2B).

### Шаг 2. Создать пакет языка

`lang/foo/foo.go`:

```go
// Package foo registers the Foo front-end.
package foo

import (
	grammar "github.com/<owner>/tree-sitter-foo/bindings/go" // или .../internal/grammars/foo

	"github.com/notrobot1/monoglot/core"
	"github.com/notrobot1/monoglot/tsconv"
)

// Spec is the tree-sitter specification for Foo.
var Spec = &tsconv.Spec{
	Name:     "foo",
	Language: grammar.Language,
	Hooks:    tsconv.Hooks{Stmt: stmt, Expr: expr},
}

func init() {
	core.Register(core.Language{
		Name:       "foo",
		Aliases:    []string{"foolang"},     // для ConvertLang и флага -lang
		Extensions: []string{".foo"},        // с точкой; можно составные: ".blade.php"
		Filenames:  nil,                     // точные имена файлов: "Gemfile"
		Shebangs:   nil,                     // интерпретаторы из "#!": "foo"
		Parser:     Spec,
		Refine:     nil,                     // перенаправление по содержимому (см. lang/c: .h → cpp)
	})
}

func stmt(c *tsconv.Conv, n *tsconv.Node) ([]core.Stmt, bool) { return nil, false }
func expr(c *tsconv.Conv, n *tsconv.Node) (core.Expr, bool)   { return nil, false }
```

Для своего парсера вместо `Parser: Spec` пишем `Parser: core.ParserFunc(Parse)`.

### Шаг 3. Зарегистрировать

В `lang/all/all.go` добавляем строку (список отсортирован):

```go
_ "github.com/notrobot1/monoglot/lang/foo"
```

Затем `go mod tidy` и `go build ./...`. Первая сборка новой грамматики занимает
от десятков секунд до минут.

### Шаг 4. Написать пример и посмотреть на дерево

1. Пишем `testdata/samples/sample.foo` с **той же программой**, что и в остальных
   примерах: функция `loadUsers(db, limit)` с запросом, циклом, условием, `+= 1`,
   печатью, `else continue` и `return count`. Плюс класс или структура и импорт,
   если они есть в языке.
2. Смотрим, что получилось:
   ```bash
   go run ./cmd/monoglot testdata/samples/sample.foo          # псевдокод
   go run ./cmd/monoglot -names testdata/samples/sample.foo   # с именами: легче искать ошибки
   go run ./cmd/monoglot -tree testdata/samples/sample.foo    # дерево tree-sitter с именами полей
   ```
3. Сравниваем с эталоном из `canonical` в `monoglot_test.go`.

### Шаг 5. Дописывать хуки, пока вывод не совпадёт

Типичный порядок работы:

1. Находим в выводе неправильное место (`EXPR`, пропавший оператор, лишний `VAR_INIT`).
2. В `-tree` смотрим вид узла и его поля.
3. Добавляем `case "<вид узла>":` в `stmt` или `expr`, по возможности переиспользуя
   готовые методы `Conv` (`c.If`, `c.For`, `c.Func`, `core.MakeCall`, …).
4. Повторяем.

Частые случаи и куда смотреть за готовым решением:

| Проблема | Пример решения |
|---|---|
| вызов метода разложен на соседние узлы-селекторы | `lang/dart` (`group`, `applySel`) |
| всё в языке — вызовы (`def`, `if` — это `call`) | `lang/elixir` |
| язык на выражениях: `let … in`, последнее значение — результат | `lang/ocaml` (`block`), `lang/commonlisp` |
| плоский список с маркерами `END-IF` вместо вложенности | `lang/cobol` (стек `builder`) |
| бинарные операторы без вложенности, нужны приоритеты | `lang/cobol` (`climb`), `lang/powershell` (`fold`) |
| `a(i)` — то ли вызов, то ли индекс | `lang/fortran` (`arrays`) |
| макросы ломают разбор | `lang/c` (`Prepare` заменяет их пробелами той же длины) |
| сигнатура и тело функции — соседние узлы | `lang/dart` (`members`) |
| шаблонизатор с кодом внутри | `lang/blade` (PHP-фрагменты), `lang/razor` (понижение в C#) |
| конфигурационные данные | `internal/cfg` (используется JSON и YAML) |
| у языка нет объявлений переменных | `Dynamic: true` |
| вырезанный метод не разбирается вне класса | `Wrappers` (`tsconv.ClassWrappers`) |
| двусмысленное расширение (`.h`) | `Refine` в `lang/c` |

### Шаг 6. Тесты

1. Сгенерировать эталон: `go test . -update`. Появится `testdata/golden/sample.foo.txt`.
   **Просмотрите его глазами** перед коммитом.
2. Если вывод `loadUsers` совпадает с каноническим побайтово, добавьте
   `"sample.foo"` в список `TestSameAcrossLanguages` в `monoglot_test.go`.
   Если язык не может совпасть по объективной причине (нет `continue`,
   обязательная форматная строка в `print`), не добавляйте.
3. Добавьте расширение в `TestDetect`.
4. Если язык с классами, добавьте вырезанный метод с отступом в `TestSnippets`.
5. Прогнать всё: `go vet ./... && go test ./...`.

### Шаг 7. Проверить на реальном коде

Небольшие примеры не находят всего: панику в `for` с полем `increment` нашёл
только прогон по jQuery. Прогоните конвертер по нескольким сотням настоящих файлов
языка и проверьте:

- нет ошибок и паник (паника перехватывается в `Spec.Parse` и превращается в ошибку
  `conversion panic`, но файл при этом теряется целиком);
- доля `EXPR` в выводе: у хорошо поддержанных языков 0–2%;
- нет зависаний (рекурсия ограничена глубиной 1500).

Самые частые `EXPR` удобно искать так:

```bash
for f in $(find path/to/corpus -name '*.foo' | head -200); do monoglot -names "$f"; done \
  | grep EXPR | sed 's/^ *//' | sort | uniq -c | sort -rn | head -20
```

### Шаг 8. Документация

Добавьте строку в таблицу «Поддерживаемые языки» в корневом `README.md`
(язык, пакет, расширения, способ разбора) и поправьте общее число языков.

## 4. Чек-лист файлов

| Файл | Что сделать |
|---|---|
| `lang/foo/foo.go` | создать: `Spec` или `ParserFunc`, `core.Register`, хуки |
| `internal/grammars/foo/` | только при встраивании: `src/`, `binding.go`, `LICENSE` |
| `lang/all/all.go` | добавить импорт |
| `go.mod` / `go.sum` | `go get` + `go mod tidy` (если грамматика подключается модулем) |
| `testdata/samples/sample.foo` | создать пример |
| `testdata/golden/sample.foo.txt` | сгенерировать `go test . -update` и проверить |
| `monoglot_test.go` | `TestSameAcrossLanguages`, `TestDetect`, при необходимости `TestSnippets` |
| `README.md` | строка в таблице языков, число языков |

## 5. Подводные камни, на которые уже наступали

- **Шаблоны `KindIs` с подстрокой опасны.** `~bool` совпал с `boolean_operator` (оператор
  `and` в Python стал литералом). `~_spec` совпал с `placeholder_type_specifier` (`auto`
  в C++) и `struct_specifier`. Предпочитайте точные имена; подстроки — только
  когда без них никак.
- **Одинаковое имя узла в разных грамматиках может значить разное.**
  `global_statement` в C# — это код верхнего уровня, а в Python — объявление `global x`.
- **Обёртка `statement`** в некоторых грамматиках (Solidity) должна проходить через
  `Stmt`, а не через `ExprAsStmt`, иначе теряются `return` и `else`.
- **`Prepare` не должен менять длину исходника** (заменяйте пробелами), иначе
  поедут позиции узлов, если они понадобятся.
- **Обёртки (`Wrappers`) принимаются только при полностью чистом разборе.**
  Иначе целый файл с парой битых макросов «улучшается» до неправильного дерева.
- **Не забывайте `else` и `continue` в эталонном примере.** Именно на них чаще
  всего расходятся языки.
- **Расширения не должны повторяться между языками.** При равной длине совпадения
  выбор был бы недетерминированным. Двусмысленные расширения решайте через `Refine`.
  Проверка: `grep -ho 'Extensions: \[\]string{[^}]*}' lang/*/*.go | grep -o '"[^"]*"' | sort | uniq -d`
  ничего не должна выводить.
- **Модули — не классы.** Пространства имён разворачиваются, иначе один и тот же код
  на Elixir и Python будет отличаться обёрткой `CLASS`.
- **Типы в выражениях** (`make([]byte, n)`, `sizeof(T)`, `new(T)`) должны становиться
  `Ident{Role: RoleType}`, а не `EXPR`. Общий движок делает это для узлов `*_type`;
  другие виды добавляйте в хук.
