terraform {
  required_providers {
    rmfinops = {
      source  = "rodrigo-morais/rmfinops"
      version = "0.2.0"
    }
  }
}

provider "rmfinops" {}

variable "eligibility_until" {
  type        = string
  nullable    = false
  description = "End date for the demonstrated entitlement, in YYYY-MM-DD format."

  validation {
    condition     = can(formatdate("YYYY-MM-DD", "${var.eligibility_until}T00:00:00Z"))
    error_message = "eligibility_until must be a valid calendar date in YYYY-MM-DD format."
  }
}

data "rmfinops_catalog" "cloudflare" {
  cloud_provider = "cloudflare"
}

resource "rmfinops_account" "lab" {
  id             = "sandbox"
  cloud_provider = "cloudflare"
  project        = "example"
  label          = "Lab billing account"
}

resource "rmfinops_registration" "queue" {
  id                = "queue"
  template_id       = "cloudflare.queues"
  account_id        = rmfinops_account.lab.id
  label             = "Queue usage"
  eligibility_until = var.eligibility_until
  offer_kind        = "recurring"
  offer_evidence    = "https://developers.cloudflare.com/queues/platform/pricing/"
  inputs = {
    account           = rmfinops_account.lab.id
    monitorCredential = "env:CLOUD_DEMO_READ"
  }
}

resource "rmfinops_policy" "standard" {
  id            = "global"
  limit_percent = 75
  mode          = "dry-run"
  fail_closed   = true
}

locals {
  service_definition = jsondecode(file("${path.module}/service.json"))
}

resource "rmfinops_service" "example" {
  id              = local.service_definition.id
  definition_json = jsonencode(local.service_definition)
}

data "rmfinops_registration_status" "queue" {
  id = rmfinops_registration.queue.id
}
