# govo

govo は、Go の値オブジェクト（Value Object）が提供する構築用・変換用の API を迂回するコードを検出するリンターである。検査するのは `//govo:protect` を付けた型だけなので、既存のコードベースにも型ごとに段階的に導入できる。

## 解決する課題

Go では、`type Code string` のような独自の型を定義しても、呼び出し側は `Code("...")` で直接構築できる。文字列リテラルなどの型なし定数も、引数や代入ではその型へ暗黙的に変換される。コンストラクタに検証を実装しても、呼び出し側はそれを迂回できる。そのため、型を定義するだけではドメインルールを強制できない。

govo は、型を宣言するファイルの中で `//govo:factory`、`//govo:converter`、`//govo:op` のいずれかを付けた関数を、信頼境界とみなす。それ以外の場所では、同じファイルのマーカーのない関数や同じパッケージの別のファイルも含めて、直接構築と内部表現への変換を検出し、マーカー付きの API を使うように促す。

## 使用例

型を宣言するファイルに、入力を検証するコンストラクタと内部表現を返すメソッドを実装し、それぞれにマーカーを付ける。

```go
// code.go
package domain

import "errors"

//govo:protect
type Code string

//govo:factory
func NewCode(s string) (Code, error) {
    if s == "" {
        var zero Code
        return zero, errors.New("empty code")
    }
    return Code(s), nil
}

//govo:converter
func (c Code) String() string {
    return string(c)
}
```

別のファイルでの使用例を次に示す。

```go
code, err := NewCode("ABC") // 許可: 検証を行う API で構築する
if err != nil {
    return err
}
raw := code.String()       // 許可: 公開 API で取り出す

_ = Code("ABC")           // GOV001: 直接構築。//govo:factory を付けた関数を使う
var bypass Code = "ABC"   // GOV001: 型なし定数からの暗黙的な構築
_ = string(code)          // GOV002: 直接取り出し。//govo:converter を付けた関数を使う
_ = code == "ABC"         // GOV003: 型なし定数との比較
```

直接構築できるのは `factory` または `op` を付けた関数だけであり、内部表現へ直接変換できるのは `converter` または `op` を付けた関数だけである。型なし定数からの暗黙的な構築と、型なし定数を使う比較や演算は、マーカー付きの関数の中でも検出する。ただし、`scalar` を付けた関数での[定数によるスケーリング](#型なし定数によるスケーリング)は検出しない。型の宣言ファイルにある `const` 宣言は例外で、`const Admin Code = "ADMIN"` や `const Guest = Admin + "-guest"` のように、マーカーなしで型を構築できるが、その型から取り出すことはできない。

## インストールと使い方

次のいずれかの方法でインストールする。

| 方法 | コマンド                                            | 要件                                                       |
| ---- | --------------------------------------------------- | ---------------------------------------------------------- |
| Go   | `go install github.com/aqyuki/govo/cmd/govo@latest` | Go 1.27.0 以降                                             |
| mise | `mise use -g github:aqyuki/govo@latest`             | mise、および使用するプラットフォーム向けのリリースバイナリ |

mise のコマンドは、リリースバイナリをインストールし、mise のグローバル設定に govo を追加する。シェルで mise を有効化した状態で、次のコマンドを実行する。

```sh
govo ./...
```

## CLI の使い方

```text
govo [flags] [packages]
go vet -vettool=/absolute/path/to/govo [go vet flags] [govo flags] [packages]
```

パッケージは、`./...`、`./internal/domain`、`example.com/app/...` のような通常の Go のパッケージパターンで指定する。パッケージの引数がない場合は `./...` を検査する。個々の `.go` ファイルは受け付けないため、代わりにそのファイルを含むパッケージを指定する。

### フラグ

| フラグ | デフォルト | 効果 |
| --- | --- | --- |
| `-config` | *（カレントディレクトリの `.govo.yaml`）* | YAML 設定ファイルのパス。指定すると [`.govo.yaml` の探索](#設定)を行わない。指定したファイルが存在しない場合はエラーになる |
| `-tags` | なし | パッケージを読み込むときのファイルの選択に使うビルドタグ。カンマまたは空白で区切る |
| `-test` | `true` | テストパッケージも読み込む。読み込んだうえで `_test.go` ファイルの報告だけを省く場合は、代わりに [`tests: false`](#設定) を設定する |
| `-json` | `false` | 診断を JSON で出力する。各診断の `category` は[ルール ID](#診断) になる |
| `-c` | `-1` | 各診断の前後 `N` 行のソースコードを出力する |
| `-V=full` | | バージョンを出力して終了する |

`-test`、`-json`、`-c`、`-V` は `go/analysis` が提供するフラグである。`go/analysis` のデバッグ用とプロファイリング用のフラグ（`-debug`、`-cpuprofile`、`-memprofile`、`-trace`）も使用できる。`govo help` または `govo -help` を実行すると、この使い方を表示する。

単独で実行したコマンドの終了ステータスは、診断がなければ `0`、診断を報告した場合は `3`、コマンドラインが不正な場合は `2`、パッケージを読み込めないか解析に失敗した場合は `1` になる。CI のチェックは、終了ステータスが 0 以外であれば失敗させる。

### go vet からの実行

```sh
go vet -vettool="$(command -v govo)" ./...
go vet -vettool="$(command -v govo)" -tags=integration -config="$PWD/.govo.yaml" ./...
```

パッケージパターンと `-tags` は `go vet` 自身が処理する。govo が診断を報告すると、`go vet` はステータス `1` で終了する。`go vet -help` は go vet 自身の使い方を表示し、govo のフラグについては `govo help` を参照するように案内する。`go vet` は、パッケージごとに 1 回、そのパッケージのディレクトリで govo を起動するため、`.govo.yaml` と `-config` の相対パスはそのディレクトリを基準に解決される。1 つの設定をすべてのパッケージに適用するには、`-config` に絶対パスを渡す。

## 設定

設定はすべて省略できる。次の YAML は、使用できるすべてのキーをデフォルト値とともに示す。

```yaml
tests: true               # true | false

ignore:
  missing-reason: off     # off | error
```

| キー | 値 | デフォルト | 効果 |
| --- | --- | --- | --- |
| `tests` | `true`、`false` | `true` | `_test.go` ファイルの診断を報告する |
| `ignore.missing-reason` | `off`、`error` | `off` | `error` の場合、`// reason` のない [`//govo:ignore`](#診断を抑制する) を `GOVD003` として報告する |

- 設定ファイルは、ツールのカレントディレクトリにある `.govo.yaml` である。親ディレクトリは探索せず、ファイルが存在しない場合はデフォルト値を使う。
- [`-config`](#フラグ) で 1 つのファイルを指定すると、そのファイルだけを読み込み、`.govo.yaml` より優先する。
- `tests` を `test` と書き間違えたような未知のキーと、既知のキーに対する不正な値は、エラーになる。
- govo に警告レベルはなく、どの診断でもコマンドは失敗する。

## ディレクティブ

ディレクティブはすべて `//govo:name` 形式の行コメントで、`//` の後に空白を入れずに書く。

| ディレクティブ | 付ける対象 | 効果 |
| --- | --- | --- |
| `//govo:protect` | 直後の型宣言 | その型を保護する。引数は取らない |
| `//govo:factory [types]` | 型の宣言ファイルにある、直後の関数またはメソッド | 指定した保護対象の型を直接構築することを許可する |
| `//govo:converter [types]` | 型の宣言ファイルにある、直後の関数またはメソッド | 指定した保護対象の型から内部表現を直接取り出すことを許可する |
| `//govo:op [types]` | 型の宣言ファイルにある、直後の関数またはメソッド | 指定した保護対象の型について、直接構築と直接取り出しの両方を許可する |
| `//govo:scalar [types]` | 指定した型の `factory` または `op` | 指定した数値型に対して、型なし定数による[乗算と除算](#型なし定数によるスケーリング)を許可する |
| `//govo:ignore [rules] [// reason]` | 後続の文もしくは宣言、またはディレクティブ自身がある行 | 列挙したルールの[診断を抑制する](#診断を抑制する)。ルールを列挙しない場合は、すべてのルールの診断を抑制する |

### 型を保護する

`protect` は 1 つの型宣言に適用され、`type (...)` グループ全体には適用されない。グループの中では、保護する型ごとにディレクティブが必要になる。

```go
type (
    //govo:protect
    Code string

    //govo:protect
    RegionCode string

    Label string // 保護されない
)
```

### マーカー

型の宣言ファイルにある `const` 宣言での構築を除き、直接変換を許可するのは、`factory`、`converter`、`op` のいずれかを付けた関数の中だけである。`factory` は、指定した型を構築できる。空でない複合リテラルによる構築と、名前のない配列・スライス・マップ型の値からの暗黙的な変換による構築も含む。`converter` は、指定した型から内部表現を取り出せる。どちらも、許可するのはそれぞれの方向だけである。`op` は、`func (c Code) Upper() Code` のように、ある値から同じ型の別の値を導く、信頼境界の内側の操作であり、構築と取り出しの両方を行える。保護対象の型どうしの変換には、変換先の型の `factory` または `op` と、変換元の型の `converter` または `op` の両方が必要になる。`(*string)(&code)` や、スライスからの `(*ID)(raw)` のように、保護対象の値の記憶領域を別の型として共有するポインター変換は、読み取りと書き込みの両方を可能にする。そのため、関係する保護対象の型のそれぞれについて、両方向の許可が必要になる。マーカー付きの関数の中にある関数リテラルは、その関数と許可を共有する。

```go
//govo:op
func (c Code) Upper() Code {
    return Code(strings.ToUpper(string(c)))
}
```

マーカーは、エクスポートされているかどうかにかかわらず関数とメソッドに付けられるので、内部のヘルパーにも付けられる。マーカーは関数の形状も検査する。検査は指定した型ごとに行い、検査を通らない型は `GOVD001` として報告し、マーカーから除外する。その型については、マーカーは何も許可しない。

| マーカー | 指定した型が検査を通る条件 |
| --- | --- |
| `factory` | 戻り値のいずれかがその型そのものである。ジェネリック型の場合は、`List[T]` や `List[int]` のような任意のインスタンスでよい。`(Code, error)` は通るが、`*Code` と `[]Code` は通らない |
| `converter` | レシーバーまたは引数のいずれかが、その型またはその型へのポインターである。ジェネリック型の場合は、そのインスタンスでよい。戻り値に制限はない |
| `op` | 上記の両方を満たす。つまり、その型またはその型へのポインターを受け取り、かつ戻り値のいずれかがその型そのものである |

- ファイルが宣言する保護対象の型が 1 つだけの場合は、型名を省略できる。2 つ以上の場合は、型名を指定する。
- 複数の型を指定するには、1 行に空白区切りで列挙するか、ディレクティブを繰り返す。どちらの書き方でも、指定する型の集合は同じになる。
- 型とは別のファイルにある宣言に付けたマーカーは、`GOVD001` として報告し、無視する。
- 1 つの関数では、ディレクティブの種類ごとに各型を 1 回だけ指定する。型の重複と、同じ関数の `op` がすでに指定している型に対する `factory` または `converter` は、`GOVD004` として報告する。

```go
//govo:factory Code RegionCode
func NewCodes(s string) (Code, RegionCode, error) { /* ... */ }

//govo:converter Code
//govo:converter RegionCode
func DescribeCodes(c Code, r RegionCode) string { /* ... */ }
```

### 型なし定数によるスケーリング

`amount * 3` では、Go は定数 `3` に `Amount` 型を与える。しかし、この `3` が意味するのは金額ではなく無次元の係数であり、`amount * Amount(3)` と書くと、`3` は金額であるという意味になる。`//govo:scalar` は、保護対象の数値型の `factory` または `op` で、型なし定数をそのまま使ってその型を乗算・除算できるようにする。

```go
//govo:protect
type Amount uint

//govo:op
//govo:scalar
func (a Amount) Half() Amount { return a / 2 }

//govo:factory
//govo:scalar
func AmountFromYen(yen uint) Amount { return Amount(yen) * 100 }
```

- 定数がスカラーになるのは、`*` のどちらかのオペランドである場合と、`/` の除数である場合である。`*=` と `/=` も含む。`a + 1`、`a > 0`、`a % 3`、`100 / a`、`a++` では、定数は引き続き金額として扱われ、`GOV003` として報告される。
- スカラーになるのは、名前付きのものを含む型なし定数だけである。変数を係数にする場合は、`a * Amount(n)` のような変換が引き続き必要になる。
- `scalar` を付けた関数の外では、型の宣言ファイルにある `const` 宣言を除き、型なし定数によるスケーリングを `GOV003` として報告する。代わりに `Half` のようなメソッドを呼び出す。
- このディレクティブは、マーカーの前にも後にも書ける。型の指定方法はマーカーと同じである。

### 診断を抑制する

`//govo:ignore` は、文または宣言の直前に単独行として書くか、行末に書く。ルール ID はカンマで区切り、その後に golangci-lint と同じ `// reason` の形式で理由を書く。

```go
//govo:ignore GOV001 // 外部仕様との互換性のために必要
UseCode("ABC")

_ = code == "ABC" //govo:ignore GOV003 // 移行中の一時的な例外
```

| 書く位置 | 対象 |
| --- | --- |
| 行末 | その物理行に原因があるすべての診断 |
| 単独行 | 後続の文または宣言（複数行にわたる場合も含む）と、そこまでの間にあるディレクティブ（doc コメントの残りの部分など） |
| `if`、`for`、`switch`、`select` の前の単独行 | 条件や初期化文などのヘッダーだけ。ブロックは対象外 |
| `case`、`default` の前の単独行 | 節の式または通信操作だけ。コロンより後の文は対象外 |

`//govo:ignore` は、1 つの対象につき 1 つだけ書く。同じ対象に対して 2 回以上列挙したルール ID、ルール ID のない `//govo:ignore` の 2 つ目以降、およびルール ID を列挙した `//govo:ignore` と併記した、ルール ID のない `//govo:ignore` は、`GOVD004` として報告する。この場合、列挙したルール ID は有効なまま残る。この報告は抑制できない。

単独行のコメントの効果は、`defer func() { ... }()` のような関数リテラルの本体には及ばない。ブロック全体を抑制する方法はない。[`ignore.missing-reason`](#設定) が `error` でない限り、理由は省略できる。`//govo:ignore` は、理由の欠落や未知のルール ID など、それ自身に関する診断を抑制しない。

<details>
<summary>ignore の対象の決まり方</summary>

- 後続の文または宣言は、コメントを含む宣言リスト、`const`/`var`/`type` グループ、ブロック、節のうち、最も内側のものの中だけで探索する。
- ブロックの末尾にあるコメントと、複数行にわたる呼び出しの引数の間など、式の内側にあるコメントには対象がない。
- ラベルによって対象が変わることはない。`L: for ...` の前のコメントは、その `for` のヘッダーを対象とする。
- 複数行にわたる呼び出しで、閉じ括弧の行の末尾に書いたコメントは、別の行にある引数を対象としない。

</details>

### 無効・未使用・冗長なディレクティブ

無効なディレクティブは無視するが、同じ位置にある他の有効なディレクティブは引き続き適用する。`//govo:ignore` に列挙したルール ID は有効なものだけを残し、有効なものが 1 つもない場合は `//govo:ignore` 全体を無視する。

| ディレクティブ | 報告 |
| --- | --- |
| `//govo:foo` | `GOVD001: unknown govo directive "foo"` |
| `//govo:protect Code` | `GOVD001: protect does not accept arguments` |
| 型宣言の直前にない `//govo:protect` | `GOVD001: protect is not attached to a type declaration` |
| 型エイリアスに付けた `//govo:protect` | `GOVD001: protect requires a defined type` |
| `type Point struct{ X, Y int }` に付けた `//govo:protect` | `GOVD001: protect requires a basic, array, slice, or map underlying type` |
| 関数またはメソッドの直前にない `//govo:factory` | `GOVD001: factory requires a function or method` |
| 保護対象の型が複数あるファイルの `//govo:factory` | `GOVD001: factory requires a type name unless this file declares exactly one protected type` |
| `Other` がこのファイルの保護対象の型ではない場合の `//govo:factory Other` | `GOVD001: factory: Other is not a protected type declared in this file` |
| `Code` を返さない関数に付けた `//govo:factory Code` | `GOVD001: factory: Code is not returned by this API` |
| `Code` を受け取らない関数に付けた `//govo:converter Code` | `GOVD001: converter: Code is not accepted by this API` |
| `Code` が数値型ではない場合の `//govo:scalar Code` | `GOVD001: scalar: Code does not have a numeric underlying type` |
| `Amount` の `factory` でも `op` でもない関数に付けた `//govo:scalar Amount` | `GOVD001: scalar: this API is not a factory or op of Amount` |
| 1 つの関数に 2 回付けた `//govo:factory Code` | `GOVD004: factory: Code is named more than once for this function` |
| 1 つの関数に `//govo:op Code` とともに付けた `//govo:factory Code` | `GOVD004: factory: Code is already permitted by op Code` |
| 1 つの文の前に 2 回書いた `//govo:ignore GOV001` | `GOVD004: redundant ignore rule GOV001; another ignore directive already suppresses it here` |
| `//govo:ignore GOV001,GOV001` | `GOVD004: redundant ignore rule GOV001; it is listed more than once` |
| 1 つの文の前に書いた `//govo:ignore` と `//govo:ignore GOV001` | `GOVD004: redundant ignore directive; another ignore directive lists the rules to suppress here` |
| `//govo:ignore GOV009` | `GOVD001: unknown ignore rule "GOV009"` |
| `//govo:ignore GOVD002` | `GOVD001: ignore rule GOVD002 cannot be suppressed` |
| 付ける対象がない `//govo:ignore` | `GOVD001: ignore is not followed by a statement or declaration` |
| 何も抑制していない `//govo:ignore` | `GOVD002: unused ignore directive` |
| `GOV003` が何も抑制していない `//govo:ignore GOV001,GOV003` | `GOVD002: unused ignore rule GOV003` |
| `ignore.missing-reason: error` を設定している場合の、理由のない `//govo:ignore` | `GOVD003: ignore directive has no reason` |

`converter`、`op`、`scalar` は、`factory` と共通するケースでは同じメッセージを報告する。`op` は、形状に関する 2 つのメッセージのどちらも報告しうる。

## 診断

ルール ID はカテゴリごとに分かれ、番号はカテゴリごとに独立している。`GOV` のルールは保護対象の型に対する操作を報告し、`GOVD` のルールはディレクティブ自体の問題を報告する。`GOVD002` を除き、どちらのルールも [`//govo:ignore`](#診断を抑制する) に列挙できる。

診断メッセージは、`GOV001: direct construction of protected type Code; use a //govo:factory function` のようにルール ID で始まる。ルール ID は診断のカテゴリにも設定する。そのため、`-json` の出力には `"category"` として含まれ、アナライザーを実行するツールは、メッセージを解析しなくても診断をルールごとに識別し、絞り込める。

| ルール | 報告する内容 |
| ------ | ------------ |
| `GOV001` | 保護対象の型の構築のうち、その型の `factory` 関数の外で行うもの（`(*string)(&code)` のようなポインター変換、空でない複合リテラル、名前のない配列・スライス・マップ型の値からの暗黙的な変換を含む）。型の宣言ファイルの外で宣言された、保護対象の型の定数。型なし定数や、比較などの型なし式からの暗黙的な構築（マーカー付きの関数の中も含む） |
| `GOV002` | 保護対象の型から別の具象型への変換のうち、その型の `converter` 関数の外で行うもの（`converter` ではない `factory` でのポインター変換と、保護対象の配列・スライス・マップから名前のない型への暗黙的な変換を含む） |
| `GOV003` | 型なし定数または型なし式との比較と演算（`x++` と `x--` を含む）、および `scalar` 関数の外での型なし定数によるスケーリング。型の宣言ファイルにある `const` 宣言は対象外 |
| `GOVD001` | 未知のディレクティブ、無効なディレクティブ、対象に付いていないディレクティブ |
| `GOVD002` | 何も抑制していない `ignore` ディレクティブ、または列挙したルールのうち何も抑制していないもの |
| `GOVD003` | [`ignore.missing-reason`](#設定) が `error` の場合の、理由のない `ignore` ディレクティブ |
| `GOVD004` | 関数がすでに持つ許可を重ねて与える `factory`、`converter`、`op`、`scalar` ディレクティブと、同じ対象に対する別の `ignore` ディレクティブと重複する `ignore` ディレクティブ |

## 対象範囲と制限

保護できるのは、基底型が真偽値、数値、文字列、配列、スライス、マップのいずれかである定義型だけである。`type List[T any] []T` のようなジェネリック型も保護できる。その場合は、すべてのインスタンスが保護され、マーカーではジェネリック型の名前を指定する（`//govo:factory List`）。`ID[User](orderID)` のような異なるインスタンス間の変換は、型の境界をまたぐ。同じモジュールの別のパッケージで宣言された保護対象の型も検査する。エクスポートされた API を通じて値が公開される、エクスポートされていない型も含む。

- ゼロ値の構築（`var code Code` や `new(Code)`）は許可する。`make`、`nil`、および `Codes{}` のような空の複合リテラルも許可する。
- 保護対象の配列・スライス・マップの要素に対する操作は報告しない。インデックスアクセス、`range`、スライス式、`len`、`append`、`copy`、`delete` などがこれにあたる。要素の読み取りや変更を禁止する必要がある場合は、エクスポートされていないフィールドを持つ構造体を使う。
- 保護対象の値どうしの比較と演算は報告しない。
- 型パラメーターまたは `unsafe.Pointer` を経由する構築や変換と、JSON、データベース、リフレクションなどの仕組みによる書き込みは、解析の対象外である。
- Go の生成ファイル（`go/ast.IsGenerated` で判定する）、ベンダリングされた依存パッケージ、外部モジュール、標準ライブラリは、解析から除外する。

govo は API の迂回を検出するが、検証ロジックが正しいことや、すべての値がコンストラクタを通ったことは保証しない。ディレクティブ、診断ルール、例外の範囲の詳細は、[検出仕様](docs/spec.md)を参照。

## 開発時のチェック

`mise install` で開発ツールをインストールした後、次のコマンドを使う。

```sh
go test ./...
mise exec -- golangci-lint run ./...
mise exec -- golangci-lint fmt
mise exec -- declscope shrink ./...
mise exec -- declscope ./...
```

`golangci-lint run` は、標準のリンターに加えて `modernize` と `wsl_v5` で検査し、gofmt、goimports、gofumpt、gci による書式との差分も報告する。`golangci-lint fmt` は、これらのフォーマッターを適用する。`go test ./...` には、govo をビルドし、単独での実行と `go vet -vettool` 経由の実行の両方を行う統合テストが含まれる。統合テストを省略するには `go test -short ./...` を使う。`go test ./...` にはプロパティテストも含まれる。[declscope](https://github.com/mpyw/declscope) は、各ファイルを名前空間とみなし、宣言がそのスコープで許可された場所でだけ使われていることと、名前がファイルの名前空間を含むことを検査する。設定は `.declscope.yaml` にある。`declscope shrink` は `declscope` より先に実行する。CI は、プルリクエストに対して、テスト、`go vet ./...`、`golangci-lint run`、declscope の 2 つのコマンドを、`go.mod` で指定した Go 1.27 だけを使って実行する。

## ライセンス

このプロジェクトは Apache License 2.0 で提供する。詳細は [LICENSE](./LICENSE) を参照。
