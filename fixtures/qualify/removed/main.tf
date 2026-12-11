# M36-02: hashicorp/local 2.9.1 from the offline mirror, default local backend. The scenario
# applies it, deletes the local_file "keep" declaration (the user's step), has Hclaro write a
# removed block with destroy = false, and plans and applies the forget. out/keep.txt must survive.
terraform {
  required_providers {
    local = {
      source  = "hashicorp/local"
      version = "= 2.9.1"
    }
  }
}

variable "token" {
  type      = string
  sensitive = true
  default   = ""
}

output "token" {
  value     = var.token
  sensitive = true
}

resource "terraform_data" "other" {
  input = "other"
}

resource "local_file" "keep" {
  filename = "${path.module}/out/keep.txt"
  content  = "keep\n"
}
