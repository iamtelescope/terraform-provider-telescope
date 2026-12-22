variable "clickhouse_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "telescope_connection" "logs" {
  slug        = "logs"
  name        = "Logs"
  description = "The ClickHouse cluster with the application logs"

  clickhouse = {
    host        = "clickhouse.internal"
    port        = 8443
    user        = "telescope"
    ssl         = true
    verify      = true
    password_wo = var.clickhouse_password
  }

  # Increase after a new password: Terraform cannot see a change of a
  # write-only value. A change made outside Terraform is seen on its own.
  secrets_wo_version = 1
}

resource "telescope_connection" "local_docker" {
  slug = "local-docker"
  name = "Local Docker"

  docker = {
    address = "unix:///var/run/docker.sock"
  }
}

variable "cluster_token" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "telescope_connection" "prod_cluster" {
  slug = "prod-cluster"
  name = "Production cluster"

  kubernetes = {
    max_concurrent_requests = 8
    credentials = {
      server   = "https://k8s.example.com:6443"
      ca_data  = file("${path.module}/ca.pem")
      token_wo = var.cluster_token
    }
  }
}
