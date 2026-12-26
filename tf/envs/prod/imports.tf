# Grafana の API で先に作ったルールを取り込む（ID は <フォルダの UID>:<ルールグループの名前>）
import {
  to = grafana_rule_group.app
  id = "notify-schedule:notify-schedule"
}
