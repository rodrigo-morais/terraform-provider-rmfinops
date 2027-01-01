terraform {
  required_providers {
    rmfinops = {
      source = "rodrigo-morais/rmfinops"
    }
  }
}

provider "rmfinops" {}

resource "rmfinops_registration" "test" {
  id          = "shared"
  template_id = "northwind.example-events"
  account     = "tenant"
  inputs = {
    scope  = "west"
    reader = "env:CLOUD_A"
    writer = "env:CLOUD_B"
  }
  eligibility_until = "2026-12-30"
  offer_kind        = "recurring"
  offer_evidence    = "https://docs.example.test/offer"

  inventory = {
    url               = "https://{region}.example.invalid/resources"
    rows              = "items"
    key               = "metadata.name"
    pagination        = "cursor"
    next              = "paging.next"
    parameter         = "after"
    resource_pattern  = "{region}/{target}"
    basename          = true
    location_url      = "https://example.invalid/locations"
    location_method   = "POST"
    locations         = "regions"
    location_key      = "code"
    location_status   = "status"
    included_statuses = "active,enabled"
    location_service  = "directory"
    location_region   = "global"
    location_token    = "marker"

    exceptions = ["eu|second"]
  }
}

data "rmfinops_registration" "view" {
  id = rmfinops_registration.test.id
}

data "rmfinops_registration_status" "view" {
  id = rmfinops_registration.test.id
}
