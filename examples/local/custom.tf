resource "rmfinops_registration" "custom" {
  id                 = "custom"
  template_id        = rmfinops_service.example.id
  account            = "workspace-account"
  label              = "Workspace writes"
  restriction_target = "workspace"
  eligibility_until  = var.eligibility_until
  offer_kind         = "recurring"
  offer_evidence     = "https://fixture.example/free-plan"
  inputs = {
    workspace         = "workspace"
    monitorCredential = "env:CLOUD_DEMO_READ"
    controlCredential = "env:CLOUD_DEMO_WRITE"
  }
}

data "rmfinops_registration_status" "custom" {
  id = rmfinops_registration.custom.id
}
