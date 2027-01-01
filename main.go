package main

import (
	"context"
	_ "embed"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	ps "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	c "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

const address = "registry.terraform.io/rodrigo-morais/rmfinops"

//go:embed VERSION
var buildVersion string

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println("terraform-provider-rmfinops", strings.TrimSpace(buildVersion))
		return
	}
	if e := providerserver.Serve(context.Background(), func() provider.Provider { return &rmProvider{} }, providerserver.ServeOpts{Address: address}); e != nil {
		log.Fatal(e)
	}
}

type rmProvider struct{}

func (*rmProvider) Metadata(_ context.Context, _ provider.MetadataRequest, r *provider.MetadataResponse) {
	r.TypeName = "rmfinops"
	r.Version = strings.TrimSpace(buildVersion)
}
func (*rmProvider) Schema(_ context.Context, _ provider.SchemaRequest, r *provider.SchemaResponse) {
	r.Schema = ps.Schema{Description: "Configure RM_FINOPS_CONTROLLER_URL and RM_FINOPS_CONTROLLER_API_TOKEN outside Terraform."}
}
func (*rmProvider) Configure(_ context.Context, _ provider.ConfigureRequest, r *provider.ConfigureResponse) {
	token := os.Getenv("RM_FINOPS_CONTROLLER_API_TOKEN")
	api, e := c.New(os.Getenv("RM_FINOPS_CONTROLLER_URL"), token)
	if e != nil || token == "" {
		r.Diagnostics.AddError("Missing connection", "Set RM_FINOPS_CONTROLLER_URL to the controller origin and RM_FINOPS_CONTROLLER_API_TOKEN to a Terraform-authorized token.")
		return
	}
	r.ResourceData = api
	r.DataSourceData = api
}
