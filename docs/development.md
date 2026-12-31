# 開発

## 開発環境

開発に使うツールは [flake.nix](../flake.nix) で管理する。

| ツール | 用途 |
|---|---|
| go | ビルドとテスト |
| golangci-lint | 静的解析と整形 |
| gnumake | 開発の操作（make のターゲット） |
| pre-commit | コミット前のチェック。開発環境に入ると、フックが自動で入る（flake.nix の `shellHook`） |
| actionlint | GitHub Actions のワークフローの lint |
| tflint | Terraform の lint |

terraform（1.17 以上）は flake に入れていないので、別に入れる。unfree で cache.nixos.org にビルド済みのものがなく、flake.lock を更新するたびにソースからのビルド（数分）がかかるため。CI では `hashicorp/setup-terraform` で入れる。

[direnv](https://direnv.net/) を使うと、このディレクトリに入ったときに自動でツールが PATH に入る（[.envrc](../.envrc)）。direnv を使わないときは `nix develop` を実行する。

```shell
direnv allow   # または nix develop（pre-commit のフックもここで入る）
make build
```

- devShell では `GOTOOLCHAIN=local` にしている。go.mod の `go` より新しいツールチェーンを勝手に取得せず、nixpkgs の go を使うため。そのため、go.mod の `go` は、nixpkgs の go のバージョン以下にする。
- golangci-lint は、自分をビルドした Go より新しい Go のコードを解析できない。nixpkgs の golangci-lint は同じ nixpkgs の go でビルドされているので、この組み合わせなら問題が起きない。
- ツールのバージョンは、flake.lock の nixpkgs のコミット（`rev`）で決まる。nixpkgs のコミットを進めると、すべてのツールがまとめて新しくなる。
  - 更新は Dependabot が週に1回 PR を作る。手で上げるときは `nix flake update` を実行する。
  - 実際のバージョンは `nix develop -c go version` や `nix eval --inputs-from . --raw nixpkgs#go.version` で確かめられる。

## make のターゲット

開発の操作は、すべて [Makefile](../Makefile) のターゲットにまとめている。pre-commit と CI も、これらのターゲットを呼ぶ（ローカルと CI で同じコマンドを使うため）。

| ターゲット | 内容 |
|---|---|
| `make build` | アプリをビルドする（`bin/notify-schedule`） |
| `make test` | テストを実行する（`-race` 付き）。カバレッジを `coverage.out` に書き、全体のカバレッジを出す |
| `make mutation-test` | ミューテーションテストをする（後述。結果は `mutation.json`） |
| `make cover-html` | カバレッジを HTML にする（`coverage.html`。`make test` のあとに実行する） |
| `make fmt` | コードを整形する（ファイルを書き換える） |
| `make lint` | 静的解析をする（`go vet`、golangci-lint。整形の崩れと依存の向きも確認する） |
| `make image` | コンテナイメージをビルドする（`IMAGE` で名前、`CONTAINER` で podman・docker を変えられる） |
| `make image-push IMAGE=...` | コンテナイメージを push する（`IMAGE` は push 先を含めた名前。先に `make image`） |
| `make tf-fmt` | Terraform を整形する（ファイルを書き換える） |
| `make tf-lint` | Terraform の整形の崩れと、TFLint の指摘を確認する |
| `make tf-validate` | Terraform を検証する（backend には接続しない） |
| `make tf-init ENV=dev TF_STATE_BUCKET=...` | Terraform を初期化する（Google Cloud へのログインが要る） |
| `make tf-plan ENV=dev GCP_PROJECT_ID=...` | Terraform の plan（先に `tf-init`。Cloud Run Job のイメージは `IMAGE_TAG` のタグ。既定は HEAD のコミットの SHA。`TF_PLAN_ARGS` でオプションを足せる） |
| `make tf-apply ENV=dev GCP_PROJECT_ID=...` | Terraform の apply（先に `tf-init`。`TF_APPLY_ARGS` でオプションを足せる） |
| `make smoke-test GCP_PROJECT_ID=...` | デプロイした Cloud Run Job を `--dry-run --fail-on-partial` で実行し、成功するかを確かめる |
| `make secret-update ENV=dev GCP_PROJECT_ID=... FILE=config.yaml` | 設定ファイルを Secret Manager に入れる（[configuration.md](./configuration.md)） |
| `make tidy` | `go.mod` と `go.sum` を整理する |
| `make clean` | ビルドの成果物を消す |

`make` だけを実行すると、ターゲットの一覧が出る。

## CI

PR（`develop`・`main` 向き）で [.github/workflows/ci.yml](../.github/workflows/ci.yml) が動く。`develop`・`main` への push では、CD（後述）から同じワークフローが呼ばれる。

- ローカルと同じツールを使うため、flake.nix の devShell の中で make のターゲットを実行する（`nix develop -c make lint` など）。`make lint` だけだと、ランナーにあるツールが使われてしまう。
- 実行するのは `make lint`・`make test`・`make build`、ワークフローの lint（actionlint）、`make tf-lint`・`make tf-validate`。別のジョブで、コンテナイメージのビルド（`make image`）も確かめる（push はしない。CD から呼ばれたときは、イメージを成果物 `container-image` に7日間残す）。
- カバレッジは、実行結果の画面（ジョブのサマリー）に全体と関数ごとの値を出し、HTML のレポート（`coverage.html`）と `coverage.out` を成果物（`coverage-report`、30日間）に残す。
- ファズテストは、`go test` ではシード（`f.Add` の入力）だけを実行する。入力を生成して探すときは、手元で `go test -fuzz=<名前> ./<パッケージ>` を実行する。
- [.github/workflows/mutation-test.yml](../.github/workflows/mutation-test.yml) が、週に1回（月曜の朝）ミューテーションテストをする。コードをわざと壊し（条件を逆にするなど）、テストが失敗するかを確かめるもので、[gremlins](https://github.com/go-gremlins/gremlins) を使う（バージョンは Makefile で固定する）。
  - テストが失敗しなかった箇所があれば、issue にまとめる。なくなったら、その issue を自動でクローズする。
  - 手元では `make mutation-test` で確かめられる（1分ほど）。`cmd/notify-schedule/main.go`（依存を組み立てるだけ）は対象にしない。
- キャッシュ
  - nix で入れるツールはキャッシュせず、cache.nixos.org からビルド済みのものを毎回ダウンロードする。GitHub Actions のキャッシュから復元するより速いため。バージョンは flake.lock で決まるので、毎回ダウンロードしても変わらない。
  - Go のモジュール・ビルドのキャッシュと、golangci-lint の解析のキャッシュ：キーは go.mod・go.sum・flake.lock のハッシュ。
  - コンテナイメージの中でビルドする Go のキャッシュ：キーは Containerfile・go.mod・go.sum のハッシュ。`docker build` に `--build-context` で渡す（Containerfile の `go-build-cache`）。
  - キーが違う古いキャッシュは復元しない。使わなくなったモジュールが残って大きくなり続け、復元に時間がかかるため。flake.lock・go.mod・Containerfile を変えた直後の CI だけ、取得とビルドをやり直すので遅くなる。
  - キャッシュを保存するのは、`develop`・`main` への push のときだけ。PR では読むだけにする。
    - GitHub Actions のキャッシュは、作ったブランチと、そのブランチに向いた PR でしか使えない。PR で作ったキャッシュはその PR でしか使えず、リポジトリのキャッシュの容量（10GB。超えると古いものから消える）を埋めるだけになるため。
    - develop のキャッシュは develop 向きの PR で、main のキャッシュは main 向きの PR（リリースの PR）で使われる。
- PR では、関係するファイル（Go・tf・flake・Containerfile・ワークフローなど）が変わっていなければ、lint などのジョブをスキップする（最初の `Detect changes` で判定する）。どの PR でも、結果をまとめる `CI result` を報告する（develop の必須チェック）。
- PR では、向き先の環境で Terraform の plan を実行し、結果を PR にコメントする。Cloud Run Job のイメージのタグは、今デプロイされているもの（state にあるもの）にする。PR の head のコミットのタグにすると、何を変えた PR でも毎回 Job の差分が出るため。マージ後の CD では、そのコミットのイメージに必ず更新される。
- PR のタイトルは Conventional Commits の形（`feat: ...`、`fix(cli): ...` など）にする。[.github/workflows/label-pr-by-title.yml](../.github/workflows/label-pr-by-title.yml) がタイトルからラベルを付ける（形が違うときは失敗する）。

## CD

`develop`・`main` への push で [.github/workflows/cd.yml](../.github/workflows/cd.yml) が動き、`develop` は dev、`main` は prod に出す。Actions の画面から手で動かすこともできる（`develop`・`main` のときだけ出す）。

1. CI（`ci.yml`）を呼び、通ったら次に進む。
2. CI がビルドしたコンテナイメージ（成果物 `container-image`）を、Artifact Registry に push する（`make image-push`）。
   - タグはコミットの SHA。タグは上書きできないので、同じコミットのイメージがもうあるときは、push を飛ばす。
   - 成果物は7日で消える。それより後に Deploy だけを再実行すると失敗するので、CD を最初から動かし直す。
3. `make tf-init`・`make tf-apply` で、Terraform を apply する（承認は待たない。差分は PR の plan のコメントで確かめておく）。Cloud Run Job のイメージは、2 のコミットの SHA のタグにする。
4. `make smoke-test` で、デプロイした Job を `--dry-run --fail-on-partial` で実行する（実際のカレンダーを読み、nandemo-oshirase には `dry_run` で送る。読めないカレンダーが1つでもあれば失敗）。失敗したら CD を失敗にする。

- GitHub の Environment（`develop`・`prod`）の secrets で、Workload Identity 連携で認証する。
- 同じブランチのデプロイは順に行う（途中で取り消さない）。

## リリース

`develop` で開発し、`main` へのマージで prod にリリースする。バージョンは SemVer のタグ（`vX.Y.Z`）。

1. Actions の画面で「Create release PR」（[.github/workflows/release-pr.yml](../.github/workflows/release-pr.yml)）を実行する。`develop` → `main` のリリース PR ができる（すでにあれば更新される）。
   - タイトルは `release: <次のバージョン> (develop → main)`、本文はリリースノート。
2. リリース PR を **「Create a merge commit」で** マージする（スカッシュすると、中身の PR がバージョンの計算に数えられなくなる）。
3. `main` の CD が prod にデプロイし、スモークテストが通ったら、次を行う。
   - 次のバージョンのタグを打つ。前のタグからの PR のラベルで決める（`breaking`: メジャー、`feat`: マイナー、それ以外: パッチ。ラベルは PR のタイトルから付く）。
   - GitHub リリースを作る。ノートは [.github/release.yml](../.github/release.yml) の見出しに振り分ける。
   - prod の Artifact Registry のイメージ（コミットの SHA のタグ）に、同じバージョンのタグも付ける。
   - `main` → `develop` の PR を作り、マージコミットでマージする（`develop` の履歴からもタグを辿れるようにするため）。自動でマージできないときは、PR が開いたまま残り、CD が失敗する。

- 手でタグを push したときも、[.github/workflows/release.yml](../.github/workflows/release.yml) が GitHub リリースを作る。
- ワークフローの中身は [zaki3mymy/actions](https://github.com/zaki3mymy/actions) の再利用ワークフロー（`next-tag.yml`・`create-release.yml`・`release-pr.yml`・`back-merge.yml`）。
- リリース PR と取り込みの PR は、GitHub App のトークンで作る（シークレットの `BACK_MERGE_APP_CLIENT_ID`・`BACK_MERGE_APP_PRIVATE_KEY`）。

## Dependabot

[.github/dependabot.yml](../.github/dependabot.yml) で、次の更新 PR を週に1回作る。PR のタイトルは `chore(deps): ...` などの形にしている。

| 対象 | 内容 |
|---|---|
| `github-actions` | ワークフローのアクション（SHA で固定したものも、SHA とバージョンのコメントを更新する） |
| `terraform` | Terraform のプロバイダ（`tf/envs/dev`・`tf/envs/prod`） |
| `docker` | Containerfile のベースイメージ（ダイジェストも更新する） |
| `gomod` | Go のモジュール（マイナー・パッチは1つの PR にまとめる） |
| `nix` | flake.lock の入力（nixpkgs を進めると、開発のツールがまとめて新しくなる） |

### 自動マージ

条件を満たす Dependabot の PR は、CI が通ると自動でマージされる（[zaki3mymy/nandemo-oshirase#171](https://github.com/zaki3mymy/nandemo-oshirase/issues/171) と同じ仕組み）。
CI の最後の `auto-merge` ジョブが判定し（[zaki3mymy/actions](https://github.com/zaki3mymy/actions) の `dependabot-auto-merge.yml`）、GitHub の auto-merge を予約する。
マージは、develop の ruleset の必須チェック（`CI result` と `label-pr-by-title / label-pr-by-title`）がそろった時点で GitHub が行う。

自動でマージされるのは、次をすべて満たす PR。

- Dependabot が作った、develop 向けの PR
- `CI result` が成功している
- メジャーアップデートを含まない（グループの PR は、どれか 1 つでもメジャーなら対象外）
- terraform に影響がない（dev の plan に差分がない。CI の対象のファイルが変わっておらず plan がスキップされた場合も含む）

条件を満たさない PR は、これまでどおり手でマージする。
一度予約したあとに条件を満たさなくなった場合（リベースで plan に差分が出たなど）は、次の CI で予約を解除する。
自動マージを止めたい PR は、PR の画面で「Disable auto-merge」を押す（ただし、Dependabot が PR を更新すると、条件を満たせば再び予約される）。

auto-merge の予約は、ruleset の対象外にしていない GitHub App（merge の App）のトークンで行う。
`GITHUB_TOKEN` でマージすると push のイベントが発火せず、develop の CD が動かないため。
App の Client ID と秘密鍵は、Dependabot secrets（`AUTO_MERGE_APP_CLIENT_ID`、`AUTO_MERGE_APP_PRIVATE_KEY`）に登録している（zaki3mymy/account-baseline で管理）。

## Terraform

アプリのリソース（Cloud Run Job など）は `tf/` で管理する。プロジェクト・API・Artifact Registry・state のバケットは、このリポジトリの外で用意している。

```
tf/modules/      # アプリのリソース（dev・prod で共通）
tf/envs/dev/     # dev（backend・provider）
tf/envs/prod/    # prod
```

- state は環境のプロジェクトのバケットに、`notify-schedule/` のキーで置く。
- リポジトリは public なので、秘密の値や個人の情報（カレンダー ID、メールアドレス、nandemo-oshirase のエンドポイントなど）は tfvars や `.tf` に書かない。プロジェクト ID も `make tf-plan` に渡す。
- Cloud Run Job のイメージ（変数 `image`）は、`make tf-plan`・`make tf-apply` が `IMAGE_TAG`（既定は HEAD のコミットの SHA）から組み立てて渡す。push していないコミットで apply すると、イメージがないので失敗する。
  - PR の plan では、PR の head のコミットのタグを渡すので、イメージの差分が毎回出る。
- PR では、CI が向き先の環境（develop 向きは dev、main 向きは prod）で plan し、結果を PR にコメントする（プロジェクト ID は伏せる）。
