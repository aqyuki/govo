# 開発エージェント向けガイド

このガイドはリポジトリ全体に適用する。実装、設定、CI を変更したときは、ここに記載した手順も実際の構成に合わせて更新する。

## プロジェクトと構成

govo は、`//govo:protect` を付けた Go の値オブジェクト（Value Object）について、直接構築、内部表現の取り出し、型なし定数との演算を検査するリンターである。`golang.org/x/tools/go/analysis` を使用し、ライブラリと CLI を提供する。

- `govo.go`: 公開 API の `govo.Analyzer`。解析のロジックは internal パッケージに置く。
- `cmd/govo/main.go`: `singlechecker` による実行。
- `cmd/govo/arg.go`: パッケージの引数がない場合の `./...` の補完、パッケージ引数の検証、vettool プロトコルの判別。
- `cmd/govo/tag.go`: `-tags` の解釈と、パッケージの読み込みへの適用。
- `cmd/govo/usage.go`: 解析ドライバーのヘルプを置き換える govo 自身のヘルプ。`arg.go` が受け付けるフラグ、および `README.md` の「CLI の使い方」と一致させる。
- `internal/analyzer/analyzer.go`: `Analyzer`、解析の流れ（`run`）、パスの状態（`state`）、すべての検査をメソッドとして持つ `checker`、解析対象のパッケージの選択。このパッケージの declscope の core である。`checker` は `analysis.Pass` に依存させない。コンテキストを変えるときは、`checker` をコピーし、そのコピーを変更する。
- `internal/analyzer/file.go`: ファイルごとの状態（`fileState`）。構文、doc コメントと宣言の対応、診断の対象かどうか、宣言された保護対象の型、`ignore` ディレクティブを持つ。
- `internal/analyzer/issue.go`: 診断の記録と、`ignore` で抑制されない診断の報告。
- `internal/analyzer/rule.go`: ルール ID。
- `internal/analyzer/protect.go`: 保護対象の型の収集と検索、およびパッケージをまたぐオブジェクト fact。
- `internal/analyzer/directive.go`: `//govo:` ディレクティブの解析と、種類ごとの検証への振り分け。
- `internal/analyzer/marker.go`: `factory`、`converter`、`op`、`scalar` の検証と、それらが与える許可、および冗長なマーカーの検出。
- `internal/analyzer/permission.go`: 保護対象の型ごとに、コードに許される直接的な使用（構築、取り出し、スケーリング、型なしの値からの構築）の集合。
- `internal/analyzer/ignore.go`: `ignore` ディレクティブの解析、診断の抑制、および冗長または未使用の `ignore` の報告。
- `internal/analyzer/ignore_target.go`: 単独行の `ignore` が対象とする文または宣言の特定と、その適用範囲。
- `internal/analyzer/walk.go`: 構築、変換、演算を見つけ、それぞれの検査に渡す AST の走査。
- `internal/analyzer/conversion.go`: 明示的な変換と暗黙的な変換（記憶領域を共有する変換を含む）が型の境界をまたぐ箇所の、報告する順での列挙と、保護対象の型に変換される型なしの値の検査。
- `internal/analyzer/crossing.go`: 変換が保護対象の型の境界をまたぐ箇所と、そのうち許可のない最初の 1 件の報告（`GOV001` または `GOV002`）。
- `internal/analyzer/operation.go`: 型なし定数との演算と比較（`GOV003`）の検査。スケーリングを含む。
- `internal/analyzer/untyped.go`: 構文による型なし式の判定。
- `internal/analyzer/builtin.go`: 組み込み関数の呼び出しの判別。
- `internal/analyzer/config.go`: YAML の設定の読み込みと検証。
- `internal/analyzer/testdata/src/{a,b,c}`: `analysistest` の入力。期待する診断と fact は `// want` で指定する。`c` は `ignore.missing-reason: error` で実行する。
- `internal/analyzer/{expression,collection,suppression}_test.go`: プロパティテスト。`pgregory.net/rapid` で、コードと、そのコードに対して報告されるべき診断を生成する。順に、各構文位置と型の各宣言方法での型なし式、配列・スライス・マップ型の値、`ignore` ディレクティブの適用範囲を対象とする。構文位置と共通の選択肢は `snippet_test.go` にあり、生成したコードは `harness_test.go` がメモリ上で解析する。
- `cmd/govo/integration_test.go` と `cmd/govo/testdata/mod`: コマンドをビルドし、別のモジュールに対して単独および `go vet -vettool` 経由で実行する統合テスト。`go test -short` ではスキップする。
- `docs/spec.md`: 検出の詳細な仕様。動作を変更する前に、関連する節を読む。
- `README.md`: 利用者向けの使い方と開発手順。

## ツールとセットアップ

- Go の最小バージョンは、`go.mod` で指定した `1.27.0` である。CI では Go 1.27 だけを検査し、すべての Go のジョブは `go.mod` から Go をセットアップする（`go-version-file`）。`actions/setup-go` が `GOTOOLCHAIN=local` を設定するため、CI でツールチェーンが切り替わることはない。統合テストのモジュールも Go 1.27.0 を必要とする。Go は `mise.toml` で管理しない。
- `mise.toml` は、Node.js、pnpm、golangci-lint、GoReleaser、declscope（`github:mpyw/declscope`）、octocov（`github:k1LoW/octocov`）のバージョンを固定する。必要に応じて `mise install` を実行する。CI では、declscope を除き、mise でツールをインストールしない。複合アクション `.github/actions/tool-version` が `mise tool --json` と jq で `mise.toml` からツールのバージョンを読み取り、ワークフローがそれを公式のアクションに渡す（たとえば、`lint` ジョブは `golangci/golangci-lint-action` に、`release.yaml` の `release` ジョブは `goreleaser/goreleaser-action` に、`coverage` ジョブは `k1LoW/octocov-action` に渡す）。declscope にはセットアップ用のアクションがないため、`declscope` ジョブが `jdx/mise-action` の `install_args` で declscope だけをインストールする。バージョンは `mise.toml` でだけ変更する。
- `.agents/skills/` には `declscope-adoption` と `declscope-authoring` のスキルがあり、`.claude/skills` はそこへのシンボリックリンクである。これらは `mise exec -- declscope skill install` でインストールしたもので、declscope を更新した後は `mise exec -- declscope skill install -f` を実行して更新する。手作業では編集しない。
- mise のツールが PATH にない場合は、`mise exec -- <command>` を使う。設定にツールの記載があっても、インストール済みとは限らない。
- JavaScript は commitlint のツールに使う。依存関係が必要な場合は、`mise exec -- pnpm install --frozen-lockfile` を実行する。通常の Go のテストに Node.js は必要ない。
- `.codex/config.toml` は `gopls mcp` を設定する。別途インストールした `gopls` が必要であり、mise ではインストールされない。
- ツールのバージョンと依存関係は、既存の設定とロックファイルに合わせる。対応する `go.sum` または `pnpm-lock.yaml` を更新するのは、意図して依存関係を更新する場合だけにする。

## 検証手順

Go のコードを変更したときは、リポジトリのルートで次のコマンドを実行する。

```sh
go test ./...
mise exec -- golangci-lint run ./...
mise exec -- declscope shrink ./...
mise exec -- declscope ./...
```

`declscope shrink` は `declscope` より先に実行する。`shrink` がエクスポートを外した宣言はそのファイルの中だけで使えるようになり、続くアナライザーがその狭いスコープを検査するためである。

整形が必要な場合は、`mise exec -- golangci-lint fmt` を実行し、差分を確認する。`.golangci.yml` は、標準のリンターに `modernize` と `wsl_v5` を追加し、gofmt、goimports、gofumpt、gci による整形も検査する。import は、標準ライブラリ、外部の依存関係、このモジュールの順にグループ化する。gofumpt の追加設定を有効にしているため、gofmt だけでは整形は完了しない。

対象を絞って確認するときは、次のコマンドを使える。Go の変更の最終検証では、テストをすべて実行する。

```sh
go test ./internal/analyzer -run TestAnalyzer
go test ./internal/analyzer -run TestLoadConfig
go test ./cmd/govo
go test ./cmd/govo -run TestIntegration
go run ./cmd/govo ./...
```

CLI または vettool との連携を変更したときは、`TestIntegration` を拡張する。必要に応じて一時ディレクトリにバイナリをビルドし、`go vet -vettool=/absolute/path/to/govo ./...` でも確認する。ローカルでの確認には、CI と同じ Go 1.27 を使う。`GOTOOLCHAIN` を設定している場合、統合テストはその値を引き継ぐ。複数のパッケージに同じ設定を使う場合は、`-config` に絶対パスを渡す。

まれにしか起きない失敗を探すときは、`go test ./internal/analyzer -run 'TestExpression|TestCollection|TestSuppression' -rapid.checks=5000` のように、入力の数を増やしてプロパティテストを実行する。rapid は、失敗した入力を `internal/analyzer/testdata/rapid` に保存する。このディレクトリは Git の管理対象外である。

ドキュメントだけを変更したときは、参照とコマンドが正しいこと、および設定と整合していることを確認する。検証を実行できない場合は、その理由と未検証の項目を報告する。

## declscope

declscope は、各ファイルを名前空間として扱う。`.declscope.yaml` は、`qualify: ondemand` と `exported: true` で命名ルールを有効にしている。そのため、名前空間が 2 つ以上あるパッケージでは、`walk.go` の `walkCall` や `conversion.go` の `checkExplicitConversion` のように、それぞれの名前にそのファイルの名前空間を含める。宣言の追加、命名、移動の前に、`.agents/skills/declscope-authoring/SKILL.md` を読む。

- 宣言は、その関心事を扱うファイルに置く。他のファイルから意図して使う場合は、その宣言に `//declscope:shared // <使う側とその理由>` を書く。
- `internal/analyzer/analyzer.go` は `//declscope:core` である。共有する宣言には、それぞれ `//declscope:shared` を明記する。ファイル単位の `//declscope:shared` は追加しない。
- 報告を消すことだけを目的として、名前をエクスポートしたり、`//declscope:ignore` を使ったり、`.declscope.yaml` を変更したりしない。`.declscope.yaml` の変更には、リポジトリの所有者の承認が必要である。

## 実装の要件

- 保護対象の型は、基底型が基本型、配列、スライス、マップのいずれかである定義型でなければならない。型エイリアス自体は新しい保護対象の型にならないが、保護対象の型のエイリアスを通じた操作は検査する。
- 信頼境界は、保護対象の型を宣言するファイルの中で `//govo:factory`、`//govo:converter`、`//govo:op` のいずれかを付けた関数である。有効な `factory T` は `T` の構築を、有効な `converter T` は `T` からの取り出しを、それぞれ指定した型とその方向に限って許可する。有効な `op T` は両方を許可する。関数リテラルは、それを囲む宣言の許可を共有する。型の宣言ファイルにある `const` 宣言は、位置を問わず、マーカーなしで保護対象の型を構築できる。定数の型にかかわらず、明示的にも、型なし定数から（演算、比較、スケーリングを含む）も構築できるが、取り出しはできない。それ以外の、マーカー付きの関数の外での変換は、そのファイルにあるマーカーのない関数とパッケージレベルの `var` 宣言も含めて報告する。保護対象の配列・スライス・マップと、同じ基底型を持つ、名前のない型との間の暗黙的な変換は、明示的な変換と同じく構築または取り出しとして扱う。保護対象の型の空でない複合リテラルは、構築として扱う。これらの型の要素に対する操作は検査しない。保護対象の値の記憶領域を別の型として共有するポインターを生成する変換（ポインター型の間の変換と、スライスから配列へのポインターへの変換）には、関係する保護対象の型それぞれの `factory` と `converter` の両方が必要であり、`GOV001` を `GOV002` より優先する。`unsafe.Pointer` を経由する変換は対象外である。型なし定数またはその他の型なし式（比較の結果、comma-ok 形式の式の真偽値、型なし定数のシフト）が関わる暗黙的な変換と演算は、マーカー付きの関数の中でも検査する。go/types は型なし式に文脈から決まる型を記録するため、型なしかどうかは、記録された型ではなく式の構文から判定する。マーカー付きの関数での唯一の例外は、数値型 `T` の有効な `factory` または `op` に付けた `//govo:scalar T` である。その関数の中では、もう一方のオペランドが `T` である `*`、`*=` のオペランドと `/`、`/=` の除数のうち、型なし定数であるもの（その他の型なし式は含まない）を無次元のスカラーとみなし、報告しない。それ以外の場所でのこのようなスケーリングは、`scalar` 関数の使用を促すヒントを付けて `GOV003` とする。
- `factory`、`converter`、`op` は、型の宣言ファイルにある関数とメソッドに、エクスポートされているかどうかにかかわらず付けられる。直接変換を許可するとともに、関数の形状を検査する（`op` は、`factory` と `converter` の両方の検査を通らなければならない）。形状の検査を通らない型は、マーカーから除外して何も許可しない。`scalar` はマーカーの後に検証するため、関数のディレクティブはどの順序で書いてもよい。
- 同じ保護対象の型への変換とインターフェースへの変換は許可する。1 つの変換に対して報告する診断は、構築と取り出しのどちらか一方だけにする。両方のルールに違反する場合は、`GOV001` だけを報告する。
- ルール ID はカテゴリの接頭辞を持ち、番号はカテゴリごとに独立している。保護対象の型のルールには `GOV` を使う。`GOV001` は構築、`GOV002` は取り出し、`GOV003` は型なし定数との演算または比較である。ディレクティブのルールには `GOVD` を使う。`GOVD001` は無効なディレクティブ、`GOVD002` は未使用の `ignore`（この診断は抑制できない）、`GOVD003` は `ignore` の理由の欠落、`GOVD004` は冗長なマーカーと `ignore` ディレクティブ（`ignore` に対するこの診断は抑制できない）である。新しいルールには、そのカテゴリの次の番号を付ける。番号は再利用しない。`ignore` は、自身に関する診断を抑制しない。列挙したルール ID に有効なものが 1 つもない `ignore` は、報告したうえで無視する。診断の位置と `ignore` ディレクティブの適用範囲は、仕様の一部として扱う。
- 生成ファイル（`ast.IsGenerated`）、ベンダリングされたパッケージ（`vendor/<import path>` にあるファイル）、外部モジュール、標準ライブラリの除外と、同じモジュールの中での、エクスポートされているかどうかを問わないすべての保護対象の型の fact の伝播を維持する。これらの境界は、Go 1.27 の vet のモジュール情報で検証する。
- 設定は、明示的な `-config`、カレントディレクトリ直下の `.govo.yaml` の順に優先する。親ディレクトリは探索しない。明示的に指定したファイルが存在しない場合は、エラーにする。デフォルトは `tests: true` と `ignore.missing-reason: off` である。`ignore.missing-reason` に指定できるのは、`off` と `error` だけである。
- ゼロ値、型パラメーターを通じた変換、リフレクションなどの仕組みによる実行時の構築は、検出の保証の対象外である。対象を広げる場合は、仕様とテストも更新する。

## テストと変更の範囲

- 診断を修正するときは、`analysistest` のフィクスチャを追加し、違反する例と許可する例の両方を検証する。変更がファイルの境界、パッケージの境界、エイリアス、抑制に関わる場合は、それに対応する例を含める。
- 値が変換される構文位置を追加するときは、`internal/analyzer/snippet_test.go` の `snippetPositions` に追加する。複数の値を返す式の値が変換される位置は、`internal/analyzer/collection_test.go` の `collectionTuplePositions` に追加する。comma-ok 形式の式の真偽値が変換される位置は、`internal/analyzer/expression_test.go` の `expressionCommaOKPositions` に追加する。`rapid.SampledFrom` と `rapid.IntRange` は先頭の候補を優先するため、候補の選択には `snippetIndex` または `snippetChoice` を使う。失敗をなくすために、生成する範囲を狭めてはならない。
- フィクスチャには、意図的な違反と、生成ファイルであることを示すヘッダーが含まれる。通常のプロダクションコードとして修正したり、`// want` コメントを削除したりしない。整形によってコメントの位置が変わった場合も、期待値を検証する。
- 設定または CLI の動作については、既存のテーブル駆動テストを拡張する。`configPath` またはカレントディレクトリを変更するテストの後始末を維持し、共有状態を扱うテストを安易に並列化しない。
- 利用者に見える動作を変更したときは、必要に応じて `docs/spec.md` と `README.md` を更新する。無関係なコードと、ユーザーの作業中の変更には手を加えない。

## CI、コミット、リリース

- `.github/workflows/check.yaml` は、プルリクエストと `main` への push で実行される。`gomod` ジョブが `go mod tidy -diff` を検査し、成功すると次のジョブが実行される。`lint` ジョブは golangci-lint（整形の検査を含む）を、`declscope` ジョブは `declscope shrink ./...`、`declscope ./...` の順に、`test` ジョブは Go 1.27 だけですべてのテスト（統合テストを含む）と `go vet ./...` を実行し、そのテストのカバレッジをアップロードする。続いて `coverage` ジョブが、octocov でカバレッジとテストの実行時間を報告する。octocov は `.octocov.yml` で設定し、`Run tests` という名前のステップの時間を計測する。import または依存関係を変更したときは、`go mod tidy` を実行する。
- `main` へのマージには、`gomod`、`lint`、`test`、`commitlint` のチェックが必須である。ジョブ ID を変更したりジョブに `name` を付けたりするとチェック名が変わり、マージできなくなる。
- PR のタイトルとコミットの件名は、Conventional Commits に従う（例: `fix(analyzer): 保護対象の型のエイリアスを検査する`）。`.github/workflows/pr-title.yaml` は、プルリクエストのオープン、編集、再オープン、push のたびに、commitlint で PR のタイトルを検査する。`commitlint.config.js` は `@commitlint/config-conventional` を使う。件名は、`printf '%s\n' 'fix(analyzer): 保護対象の型のエイリアスを検査する' | mise exec -- pnpm exec commitlint` でローカルでも検査できる。
- サードパーティのアクションはすべて、`# vX.Y.Z` のコメントを付けて完全なコミット SHA に固定する。固定した SHA は Renovate が更新する。
- `actions/checkout` には、後続のステップが Git のリモートを使う場合を除き、`persist-credentials: false` を指定する。
- キャッシュには `actions/cache` だけを使う。セットアップ用のアクションに組み込まれたキャッシュは無効にし（たとえば、`actions/setup-go` では `cache: false`、`golangci/golangci-lint-action` では `skip-cache: true`）、Go のモジュール、ビルド出力、ツールのキャッシュは、ジョブごとに `actions/cache` で保存する。Go のジョブでは、複合アクション `.github/actions/setup-go` が Go のセットアップとこのキャッシュを行う。ただし、`release.yaml` の `release` ジョブは、成果物をクリーンな状態からビルドするため、`actions/setup-go` を直接使い、キャッシュを復元しない。
- `.github/workflows/cleanup-cache.yaml` は、クローズ済みのすべてのプルリクエストのキャッシュ（`refs/pull/<number>/merge`）を、同じリポジトリのプルリクエストがクローズされたときと、1 日 1 回の定期実行で削除する。
- 配布の設定は `.goreleaser.yaml` にある。GoReleaser v2 が、macOS と Linux の amd64 と arm64、および Windows の amd64 向けにビルドする。`check.yaml` は GoReleaser を実行しないため、配布の設定を変更したときは、`mise exec -- goreleaser check` と `mise exec -- goreleaser release --snapshot --clean` で検証する。出力先は `dist/` である。
- 正式なリリースは、デフォルトブランチから `.github/workflows/release.yaml` を手動で実行して行う。入力の `tag` には、安定版の `vMAJOR.MINOR.PATCH` 形式を指定する。`validate` ジョブが、ブランチ、タグの形式、タグが存在しないことを検査し、続いて `test`（tidy の検査、`go test`、`go vet`）と `lint` を順に実行する。最後に `release` ジョブが、テスト済みのコミットにタグを付け、そのタグを push し、`goreleaser release --clean` を実行する。これにより成果物がビルドされ、GoReleaser が生成したリリースノートとともに GitHub Release が作成される。`contents: write` を持つのは `release` ジョブだけである。タグの作成、push、公開は、リリース作業を依頼された場合にだけ行う。
