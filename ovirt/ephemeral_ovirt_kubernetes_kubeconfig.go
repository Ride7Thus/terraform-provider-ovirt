package ovirt

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"

	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"gopkg.in/yaml.v3"

	"github.com/ovirt/terraform-provider-ovirt/internal/service"
)

// kubeconfigType is the only ephemeral resource. Every read issues a certificate of an
// administrator, and an ephemeral resource is not written to the plan and the state.
const kubeconfigType = "ovirt_kubernetes_kubeconfig"

// providerServer adds ephemeral resources to the provider, helper/schema has none.
type providerServer struct {
	*schema.GRPCProviderServer
	c *providerContext
}

func (c *providerContext) server(provider *schema.Provider) tfprotov5.ProviderServer {
	return &providerServer{GRPCProviderServer: schema.NewGRPCProviderServer(provider), c: c}
}

func (s *providerServer) GetMetadata(ctx context.Context, request *tfprotov5.GetMetadataRequest) (*tfprotov5.GetMetadataResponse, error) {
	response, err := s.GRPCProviderServer.GetMetadata(ctx, request)
	if err == nil {
		response.EphemeralResources = append(response.EphemeralResources, tfprotov5.EphemeralResourceMetadata{TypeName: kubeconfigType})
	}
	return response, err
}

func (s *providerServer) GetProviderSchema(ctx context.Context, request *tfprotov5.GetProviderSchemaRequest) (*tfprotov5.GetProviderSchemaResponse, error) {
	response, err := s.GRPCProviderServer.GetProviderSchema(ctx, request)
	if err == nil {
		response.EphemeralResourceSchemas[kubeconfigType] = kubeconfigSchema()
	}
	return response, err
}

func kubeconfigSchema() *tfprotov5.Schema {
	return &tfprotov5.Schema{Block: &tfprotov5.SchemaBlock{
		Description: "Access to a Kubernetes cluster of ovirt-k8s-service as an administrator, for a limited time.",
		Attributes: []*tfprotov5.SchemaAttribute{
			{Name: "kubernetes_cluster_id", Type: tftypes.String, Required: true, Description: "ID of the ovirt_kubernetes_cluster"},
			{Name: "ttl_hours", Type: tftypes.Number, Optional: true, Description: "Hours it is valid, 1 to 168, 24 if not set"},
			{Name: "kubeconfig", Type: tftypes.String, Computed: true, Sensitive: true},
			{Name: "expires_at", Type: tftypes.String, Computed: true},
			{Name: "host", Type: tftypes.String, Computed: true},
			{Name: "cluster_ca_certificate", Type: tftypes.String, Computed: true},
			{Name: "client_certificate", Type: tftypes.String, Computed: true},
			{Name: "client_key", Type: tftypes.String, Computed: true, Sensitive: true},
		},
	}}
}

type kubeconfigRequest struct {
	clusterID string
	ttlHours  int64
	values    map[string]tftypes.Value
}

func parseKubeconfigRequest(config *tfprotov5.DynamicValue) (*kubeconfigRequest, *tfprotov5.Diagnostic) {
	object, err := config.Unmarshal(kubeconfigSchema().ValueType())
	if err != nil {
		return nil, errorDiagnostic("", err)
	}
	request := &kubeconfigRequest{ttlHours: 24}
	if err := object.As(&request.values); err != nil {
		return nil, errorDiagnostic("", err)
	}
	if id := request.values["kubernetes_cluster_id"]; id.IsKnown() {
		if err := id.As(&request.clusterID); err != nil || request.clusterID == "" {
			return nil, errorDiagnostic("kubernetes_cluster_id", errors.New("must not be empty"))
		}
	}
	if ttl := request.values["ttl_hours"]; ttl.IsKnown() && !ttl.IsNull() {
		var number big.Float
		if err := ttl.As(&number); err != nil {
			return nil, errorDiagnostic("ttl_hours", err)
		}
		hours, accuracy := number.Int64()
		if accuracy != big.Exact || hours < 1 || hours > 168 {
			return nil, errorDiagnostic("ttl_hours", errors.New("must be a whole number from 1 to 168"))
		}
		request.ttlHours = hours
	}
	return request, nil
}

func errorDiagnostic(attribute string, err error) *tfprotov5.Diagnostic {
	diagnostic := &tfprotov5.Diagnostic{Severity: tfprotov5.DiagnosticSeverityError, Summary: err.Error()}
	if attribute != "" {
		diagnostic.Summary = attribute + ": " + diagnostic.Summary
		diagnostic.Attribute = tftypes.NewAttributePath().WithAttributeName(attribute)
	}
	return diagnostic
}

func (s *providerServer) ValidateEphemeralResourceConfig(ctx context.Context, request *tfprotov5.ValidateEphemeralResourceConfigRequest) (*tfprotov5.ValidateEphemeralResourceConfigResponse, error) {
	if request.TypeName != kubeconfigType {
		return s.GRPCProviderServer.ValidateEphemeralResourceConfig(ctx, request)
	}
	response := &tfprotov5.ValidateEphemeralResourceConfigResponse{}
	if _, diagnostic := parseKubeconfigRequest(request.Config); diagnostic != nil {
		response.Diagnostics = append(response.Diagnostics, diagnostic)
	}
	return response, nil
}

func (s *providerServer) OpenEphemeralResource(ctx context.Context, request *tfprotov5.OpenEphemeralResourceRequest) (*tfprotov5.OpenEphemeralResourceResponse, error) {
	if request.TypeName != kubeconfigType {
		return s.GRPCProviderServer.OpenEphemeralResource(ctx, request)
	}
	failed := func(diagnostic *tfprotov5.Diagnostic) (*tfprotov5.OpenEphemeralResourceResponse, error) {
		return &tfprotov5.OpenEphemeralResourceResponse{Diagnostics: []*tfprotov5.Diagnostic{diagnostic}}, nil
	}
	config, diagnostic := parseKubeconfigRequest(request.Config)
	if diagnostic != nil {
		return failed(diagnostic)
	}
	if s.c.kubernetes == nil {
		return failed(errorDiagnostic("", errors.New("the provider is not configured")))
	}
	values, err := s.c.issueKubeconfig(ctx, config.clusterID, config.ttlHours)
	if err != nil {
		return failed(errorDiagnostic("", fmt.Errorf("kubeconfig of cluster %s: %w", config.clusterID, err)))
	}
	for key, value := range values {
		config.values[key] = tftypes.NewValue(tftypes.String, value)
	}
	objectType := kubeconfigSchema().ValueType()
	result, err := tfprotov5.NewDynamicValue(objectType, tftypes.NewValue(objectType, config.values))
	if err != nil {
		return nil, err
	}
	return &tfprotov5.OpenEphemeralResourceResponse{Result: &result}, nil
}

// RenewEphemeralResource is never asked for, there is no RenewAt.
func (s *providerServer) RenewEphemeralResource(ctx context.Context, request *tfprotov5.RenewEphemeralResourceRequest) (*tfprotov5.RenewEphemeralResourceResponse, error) {
	if request.TypeName != kubeconfigType {
		return s.GRPCProviderServer.RenewEphemeralResource(ctx, request)
	}
	return &tfprotov5.RenewEphemeralResourceResponse{}, nil
}

// CloseEphemeralResource has nothing to do: a certificate cannot be taken back.
func (s *providerServer) CloseEphemeralResource(ctx context.Context, request *tfprotov5.CloseEphemeralResourceRequest) (*tfprotov5.CloseEphemeralResourceResponse, error) {
	if request.TypeName != kubeconfigType {
		return s.GRPCProviderServer.CloseEphemeralResource(ctx, request)
	}
	return &tfprotov5.CloseEphemeralResourceResponse{}, nil
}

func (c *providerContext) issueKubeconfig(ctx context.Context, clusterID string, ttlHours int64) (map[string]string, error) {
	issued, err := c.kubernetes.Create(ctx, service.Fields{"ttl_hours": ttlHours}, "clusters", clusterID, "kubeconfig")
	if err != nil {
		return nil, err
	}
	text, _ := issued["kubeconfig"].(string)
	values, err := parseKubeconfig(text)
	if err != nil {
		return nil, err
	}
	values["kubeconfig"] = text
	values["expires_at"], _ = issued["expires_at"].(string)
	return values, nil
}

// parseKubeconfig returns what the configuration of a provider for Kubernetes needs. The
// file has one cluster and one user. Errors do not quote it.
func parseKubeconfig(text string) (map[string]string, error) {
	var file struct {
		Clusters []struct {
			Cluster struct {
				Server    string `yaml:"server"`
				Authority string `yaml:"certificate-authority-data"`
			} `yaml:"cluster"`
		} `yaml:"clusters"`
		Users []struct {
			User struct {
				Certificate string `yaml:"client-certificate-data"`
				Key         string `yaml:"client-key-data"`
			} `yaml:"user"`
		} `yaml:"users"`
	}
	if yaml.Unmarshal([]byte(text), &file) != nil || len(file.Clusters) != 1 || len(file.Users) != 1 {
		return nil, errors.New("the service returned no kubeconfig with one cluster and one user")
	}
	values := map[string]string{"host": file.Clusters[0].Cluster.Server}
	for key, encoded := range map[string]string{
		"cluster_ca_certificate": file.Clusters[0].Cluster.Authority,
		"client_certificate":     file.Users[0].User.Certificate,
		"client_key":             file.Users[0].User.Key,
	} {
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("%s in the kubeconfig is not base64", key)
		}
		values[key] = string(decoded)
	}
	return values, nil
}
