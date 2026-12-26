terraform {
  # bucket は init のときに -backend-config で渡す（make tf-init）
  backend "gcs" {
    prefix = "notify-schedule"
  }
}
