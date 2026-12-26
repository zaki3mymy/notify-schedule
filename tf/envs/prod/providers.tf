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
