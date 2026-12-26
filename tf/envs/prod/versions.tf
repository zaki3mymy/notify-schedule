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
      version = "~> 5.2"
    }
  }
}
