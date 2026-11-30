terraform {
  required_version = ">= 1.17.0"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 8.0"
    }
    # アラートルールを管理する。prod だけで使う
    grafana = {
      source  = "grafana/grafana"
      version = "~> 4.54"
    }
  }

  # bucket は init のときに -backend-config で渡す（make tf-init）
  backend "gcs" {
    prefix = "notify-schedule"
  }
}

provider "google" {
  project = var.project_id
  region  = "asia-northeast1"

  default_labels = {
    app = "notify-schedule"
  }
}

# フォルダ notify-schedule のアラートルールだけを管理する（フォルダ・通知先・通知ポリシーはここでは管理しない）。
# 通知先は指定せず、ラベル notify="mobile" を付けて、通知ポリシーで振り分けてもらう。
#
# url と auth は、環境変数 GRAFANA_URL・GRAFANA_AUTH から読む
# （CI では GitHub の prod の Environment の Secrets GRAFANA_URL・GRAFANA_ALERTING_TOKEN から渡す）
provider "grafana" {}

module "app" {
  source = "../../modules"

  project_id  = var.project_id
  image       = var.image
  environment = "prod"

  # 毎日 21:00（Asia/Tokyo）に、明日の予定を通知する
  schedule = "0 21 * * *"
}

# ------------------------------------
# Grafana のアラートルール（prod だけ）
# ------------------------------------
locals {
  # 実行の始めに必ず出すログ（cmd/notify-schedule/run.go）。文言を変えたら、ここも直す
  run_started_log = "予定を取得して通知します"
}

# アラートルールを置くフォルダ（このリポジトリでは作らず、参照だけする）
data "grafana_folder" "app" {
  title = "notify-schedule"
}

# Grafana の API で先に作ったルールを取り込む（ID は <フォルダの UID>:<ルールグループの名前>）
import {
  to = grafana_rule_group.app
  id = "notify-schedule:notify-schedule"
}

resource "grafana_rule_group" "app" {
  name             = "notify-schedule"
  folder_uid       = data.grafana_folder.app.uid
  interval_seconds = 60

  # 毎日 21:00 の実行（dry run を除く）の開始のログが、直近 24時間15分 に1件もなければ通知する。
  # 実行が始まらなかった日（Cloud Scheduler の jobs:run の失敗など）は、21:20 ごろに通知が来る
  rule {
    name           = "notify-schedule が実行されていない（prod）"
    condition      = "B"
    for            = "5m"
    no_data_state  = "Alerting"
    exec_err_state = "Error"

    labels = {
      service  = "notify-schedule"
      env      = "prod"
      severity = "warning"
      notify   = "mobile"
    }

    annotations = {
      summary     = "notify-schedule（prod）が直近24時間15分のあいだ実行されていません"
      description = "毎日 21:00 の実行（dry run を除く）の開始ログ「${local.run_started_log}」が Loki に届いていません。Job が起動しなかった可能性があります（Cloud Scheduler の jobs:run の失敗、権限、Job の起動の失敗、ログを送る前のクラッシュなど）。Cloud Logging で Cloud Scheduler の notify-schedule のログ（AttemptFinished）と、Cloud Run Job notify-schedule の実行履歴を確認してください。必要なら gcloud run jobs execute notify-schedule --region=asia-northeast1 で手動実行します。"
    }

    data {
      ref_id         = "A"
      datasource_uid = "grafanacloud-logs"
      query_type     = "instant"

      # 24時間15分
      relative_time_range {
        from = 87300
        to   = 0
      }

      model = jsonencode({
        refId      = "A"
        editorMode = "code"
        queryType  = "instant"
        expr       = "sum(count_over_time({service_name=\"notify-schedule\", deployment_environment_name=\"prod\"} |= \"${local.run_started_log}\" | dry_run=\"false\" [24h15m]))"
      })
    }

    data {
      ref_id         = "B"
      datasource_uid = "__expr__"

      relative_time_range {
        from = 0
        to   = 0
      }

      model = jsonencode({
        refId      = "B"
        type       = "threshold"
        expression = "A"
        conditions = [{ evaluator = { type = "lt", params = [1] } }]
      })
    }
  }
}
