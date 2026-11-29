# 運用

デプロイ先（dev・prod）での操作をまとめる。どれも gcloud でログインしてから行う。以下の `<プロジェクト ID>` は、操作する環境のプロジェクト。

## 環境

| | dev | prod |
|---|---|---|
| デプロイ | `develop` へのマージで CD が行う | `main` へのマージ（リリース）で CD が行う |
| 定時の実行 | なし（手で実行する） | Cloud Scheduler が毎日 21:00（Asia/Tokyo） |
| 通知先 | dev の nandemo-oshirase | prod の nandemo-oshirase |

リリースの流れは [development.md](./development.md#リリース) を参照。

## 設定の更新

カレンダーの追加や API キーの変更は、設定ファイルを直して `make secret-update` で入れる（詳しくは [configuration.md](./configuration.md#デプロイ先の設定ファイル)）。新しい設定で `--dry-run --fail-on-partial` が通らなければ（読めないカレンダーが1つでもあれば）、古い設定のまま残る。

```shell
make secret-update ENV=prod GCP_PROJECT_ID=<プロジェクト ID> FILE=config.yaml
```

- 古いバージョンは消すので、Secret Manager から前の設定には戻せない。設定ファイルは手元に残しておく（リポジトリには入れない）。
- カレンダーを足したときは、実行用のサービスアカウントにそのカレンダーを共有する。

## 手動実行

```shell
# LINE には送らずに確かめる
gcloud run jobs execute notify-schedule --project=<プロジェクト ID> --region=asia-northeast1 --wait --args=--dry-run

# 通知を送り直す（日付を指定する）
gcloud run jobs execute notify-schedule --project=<プロジェクト ID> --region=asia-northeast1 --wait --args=--date=2026-12-24
```

フラグは [usage.md](./usage.md#フラグ) を参照。

## 実行の結果を見る

```shell
# 実行の一覧（成功・失敗）
gcloud run jobs executions list --job=notify-schedule --project=<プロジェクト ID> --region=asia-northeast1

# アプリのログ（直近1日）
gcloud logging read 'resource.type="cloud_run_job" AND resource.labels.job_name="notify-schedule"' \
  --project=<プロジェクト ID> --freshness=1d --format='value(timestamp, severity, jsonPayload.message)'
```

ログの形は [usage.md](./usage.md#ログ) を参照。終了コードが `1`（取得や通知の失敗）のときは、Job が1回だけ再実行する。

### ログ（Grafana Cloud）

ログは、Cloud Logging と同じものを Grafana Cloud にも送っている。Grafana の Explore で、データソース Loki を選び、次の LogQL で探す。

```
{service_name="notify-schedule"}
```

span の中で出したログには `trace_id`・`span_id` が付くので、ログからその実行のトレースに、トレースからその実行のログにたどれる。ログの本文・属性に入るカレンダーの ID などは、トレースと同じく伏せて送っている（下の「トレース」を参照）。ただし、設定を読む前に出したログ（設定の不備のログ）は伏せられない。

### トレース

実行ごとのトレースは Grafana Cloud で見る。Grafana の Explore で、データソース Tempo を選び、`service.name` が `notify-schedule` のものを探す。環境は `deployment.environment.name`（`dev`・`prod`）で絞り込める。

1回の実行は、次の span になる。失敗したところの span は、status が Error になる。

```
notify-schedule        1回の実行（schedule.date・schedule.calendars・schedule.events・schedule.failed_calendars・
│                      schedule.failed_calendar_labels・notify.messages・notify.dry_run）
├─ fetch_schedule      予定の取得（schedule.calendars・schedule.events・schedule.failed_calendars）
│  └─ fetch_calendar   カレンダーごとの取得（calendar.label・calendar.events）。同時に5つまで並行して取得する
│     └─ HTTP GET      Google Calendar API の呼び出し
└─ notify              通知（notify.messages・notify.dry_run）。予定がなく通知しないときは出ない
   └─ POST /notify     nandemo-oshirase の呼び出し（この下に nandemo-oshirase の span がつく）
```

一部のカレンダーの予定を取得できなかったときは、取得できた分を通知して終了コードは `0` になるが、`notify-schedule`・`fetch_schedule`・その `fetch_calendar` の span は status が Error になる。どのカレンダーかは `schedule.failed_calendar_labels` か、`fetch_calendar` の `calendar.label` でわかる。失敗した実行は、次の TraceQL で探せる。

```
{ resource.service.name = "notify-schedule" && name = "notify-schedule" && status = error }
```

カレンダーの ID は span に出さない（ラベルで見分ける）。HTTP の span の URL（`url.full`）やエラーの本文に入るカレンダーの ID は `{calendarId}`、nandemo-oshirase のエンドポイントのホストは `{nandemo-oshirase}` に置き換えて送っている。

トレースとログの送り方は [architecture.md](./architecture.md#トレースとログの送り方) を参照。

### アラート（prod だけ）

Grafana のフォルダ `notify-schedule` に、次のアラートルールを置いている（定義は [tf/envs/prod/alerting.tf](../tf/envs/prod/alerting.tf)）。ラベル `notify="mobile"` で、Grafana IRM 経由でモバイルアプリに通知される。

| ルール | 条件 | 気づけること |
|---|---|---|
| notify-schedule が実行されていない（prod） | 実行の始めのログ「予定を取得して通知します」（dry run を除く）が、直近 24時間15分 に1件もない状態が5分続く | Job が起動しなかった（Cloud Scheduler の `jobs:run` の失敗、権限、Job の起動の失敗、ログを送る前のクラッシュなど）。毎日 21:00 の実行がなければ、21:20 ごろに通知が来る |

- 通知が来たら、Cloud Logging で Cloud Scheduler の `notify-schedule` のログ（`AttemptFinished`）と、Cloud Run Job `notify-schedule` の実行履歴を見る。必要なら[手動実行](#手動実行)する。
- 実行が始まったあとの失敗（nandemo-oshirase の 429 など）では鳴らない。
- ルールの条件は、`cmd/notify-schedule/run.go` のログの文言と `dry_run` に依存している。文言を変えたら、ルールも直す。
- フォルダと、そのフォルダのアラートルールだけを書けるサービスアカウントは、account-baseline の `grafana/` で作っている。トークンは GitHub の prod の Environment の Secrets（`GRAFANA_URL`・`GRAFANA_ALERTING_TOKEN`）にあり、CD の terraform が使う。

## うまくいかないとき

### シークレットのバージョンが DESTROYED で、apply や実行が失敗する

```
Failed to access secret .../secrets/notify-schedule-config/versions/latest: Secret Version [.../versions/2] is in DESTROYED state.
```

`latest`（最後に作ったバージョン）が消されている。前の有効なバージョンには戻らないので、有効な設定を新しいバージョンとして入れる。

```shell
# 有効なバージョンを確かめる
gcloud secrets versions list notify-schedule-config --project=<プロジェクト ID>

# 有効なバージョンの中身を、新しいバージョンとして入れ直す（手元の設定ファイルを --data-file に渡してもよい）
gcloud secrets versions access <有効なバージョン> --secret=notify-schedule-config --project=<プロジェクト ID> \
  | gcloud secrets versions add notify-schedule-config --project=<プロジェクト ID> --data-file=-
```

入れたあと、元の有効なバージョンは消してよい（有効なバージョンを1つにする）。apply で失敗していたときは、続けて次の項目も行う。

### Job が「error state」で実行できない

```
FAILED_PRECONDITION: Job 'notify-schedule' cannot be run because is in an error state. Please check the job's Ready status condition.
```

Job の更新が途中で失敗すると（上のシークレットの失敗など）、Job の Ready が False のまま残る。原因を直しても、Cloud Run は自動では検証し直さない。また、Job の定義はもう新しくなっているので、CD を再実行しても Terraform は `No changes` になり、Job に触れない。Job を更新し直して、検証させる。

```shell
# Ready の状態と理由を確かめる
gcloud run jobs describe notify-schedule --project=<プロジェクト ID> --region=asia-northeast1 --format='yaml(status.conditions)'

# 中身は変えずにラベルだけ足して、更新し直す（Terraform で管理していないラベルは、差分にならない）
gcloud run jobs update notify-schedule --project=<プロジェクト ID> --region=asia-northeast1 \
  --update-labels=redeployed-at=$(date +%Y%m%d%H%M%S)
```

Ready が True になったら、CD の失敗したジョブを再実行する（スモークテストで確かめる）。

## 切り戻し

### アプリを前のリリースに戻す

ふつうは、問題の PR を develop で revert し、リリースする（いつもの流れで直す）。

急いで戻すときは、Job のイメージを前のリリースのものに差し替える。prod のイメージには、コミットの SHA のタグに加えて、リリースのタグ（`v1.2.3` など）も付いている。

```shell
gcloud run jobs update notify-schedule --project=<プロジェクト ID> --region=asia-northeast1 \
  --image=asia-northeast1-docker.pkg.dev/<プロジェクト ID>/apps/notify-schedule:v1.2.3   # 戻したいリリース
```

- これは Terraform の外での変更なので、次の CD の apply で `main` のイメージに戻る。差し替えたあとは、revert のリリースまで `main` にマージしない。
- Artifact Registry に残るイメージは、新しいものから10個まで。それより前のリリースには、この方法では戻せない。

### 通知を止める

prod の定時の実行を止めるときは、Scheduler を一時停止する。

```shell
gcloud scheduler jobs pause notify-schedule --project=<プロジェクト ID> --location=asia-northeast1
gcloud scheduler jobs resume notify-schedule --project=<プロジェクト ID> --location=asia-northeast1   # 再開
```

これも Terraform の外での変更なので、止めている間に CD が動いたら、Scheduler の状態を確かめる。
