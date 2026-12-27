package catalog

import "strings"

// Wiring describes a resource that only makes sense as part of another one: a
// listener of a load balancer, an attachment, a bucket setting. Diagrams fold it
// into its owner by default.
type Wiring struct {
	// Owner lists the attributes that name the owner.
	Owner []string
	// Consumer means the owner is instead whatever refers to this resource, as
	// long as only one thing does.
	Consumer bool
	// Silent wiring says nothing about the architecture, so its own references
	// are not carried over to the owner.
	Silent bool
}

func owner(attributes ...string) Wiring { return Wiring{Owner: attributes} }

var (
	consumer  = Wiring{Consumer: true}
	restAPI   = owner("rest_api_id")
	httpAPI   = owner("api_id")
	cluster   = owner("cluster_name")
	vpcDetail = owner("vpc_id", "default_network_acl_id", "default_route_table_id")
)

var wiring = map[string]Wiring{
	"aws_lb_listener":                           owner("load_balancer_arn"),
	"aws_lb_listener_rule":                      owner("listener_arn"),
	"aws_lb_listener_certificate":               owner("listener_arn"),
	"aws_lb_target_group_attachment":            owner("target_group_arn"),
	"aws_alb_listener":                          owner("load_balancer_arn"),
	"aws_alb_listener_rule":                     owner("listener_arn"),
	"aws_alb_target_group_attachment":           owner("target_group_arn"),
	"aws_autoscaling_attachment":                owner("autoscaling_group_name"),
	"aws_autoscaling_policy":                    owner("autoscaling_group_name"),
	"aws_autoscaling_schedule":                  owner("autoscaling_group_name"),
	"aws_autoscaling_lifecycle_hook":            owner("autoscaling_group_name"),
	"aws_appautoscaling_target":                 owner("resource_id"),
	"aws_appautoscaling_policy":                 owner("resource_id"),
	"aws_appautoscaling_scheduled_action":       owner("resource_id"),
	"aws_launch_template":                       consumer,
	"aws_launch_configuration":                  consumer,
	"aws_key_pair":                              consumer,
	"aws_eip":                                   {Owner: []string{"instance", "network_interface"}, Consumer: true},
	"aws_eip_association":                       owner("instance_id", "network_interface_id"),
	"aws_volume_attachment":                     owner("instance_id"),
	"aws_route_table_association":               owner("subnet_id", "gateway_id"),
	"aws_main_route_table_association":          vpcDetail,
	"aws_route":                                 owner("route_table_id"),
	"aws_network_acl":                           vpcDetail,
	"aws_network_acl_rule":                      owner("network_acl_id"),
	"aws_default_network_acl":                   vpcDetail,
	"aws_default_route_table":                   vpcDetail,
	"aws_default_security_group":                vpcDetail,
	"aws_vpc_dhcp_options":                      consumer,
	"aws_vpc_dhcp_options_association":          vpcDetail,
	"aws_vpc_ipv4_cidr_block_association":       vpcDetail,
	"aws_flow_log":                              vpcDetail,
	"aws_vpn_gateway_attachment":                owner("vpn_gateway_id"),
	"aws_vpn_gateway_route_propagation":         owner("vpn_gateway_id"),
	"aws_vpc_endpoint_route_table_association":  owner("vpc_endpoint_id"),
	"aws_vpc_endpoint_subnet_association":       owner("vpc_endpoint_id"),
	"aws_vpc_endpoint_connection_accepter":      owner("vpc_endpoint_service_id"),
	"aws_db_subnet_group":                       consumer,
	"aws_db_parameter_group":                    consumer,
	"aws_db_option_group":                       consumer,
	"aws_db_instance_role_association":          owner("db_instance_identifier"),
	"aws_rds_cluster_parameter_group":           consumer,
	"aws_elasticache_subnet_group":              consumer,
	"aws_elasticache_parameter_group":           consumer,
	"aws_redshift_subnet_group":                 consumer,
	"aws_msk_configuration":                     consumer,
	"aws_ecs_task_definition":                   consumer,
	"aws_ecs_cluster_capacity_providers":        owner("cluster_name"),
	"aws_ecs_capacity_provider":                 consumer,
	"aws_ecs_task_set":                          owner("service"),
	"aws_eks_addon":                             cluster,
	"aws_eks_access_entry":                      cluster,
	"aws_eks_access_policy_association":         cluster,
	"aws_eks_pod_identity_association":          cluster,
	"aws_eks_identity_provider_config":          cluster,
	"aws_efs_mount_target":                      owner("file_system_id"),
	"aws_efs_access_point":                      owner("file_system_id"),
	"aws_cloudwatch_log_group":                  consumer,
	"aws_cloudwatch_log_stream":                 owner("log_group_name"),
	"aws_cloudwatch_log_metric_filter":          owner("log_group_name"),
	"aws_cloudwatch_log_subscription_filter":    owner("log_group_name"),
	"aws_cloudwatch_event_target":               owner("rule"),
	"aws_lambda_permission":                     {Owner: []string{"function_name"}, Silent: true},
	"aws_lambda_alias":                          owner("function_name"),
	"aws_lambda_event_source_mapping":           owner("function_name"),
	"aws_lambda_function_event_invoke_config":   owner("function_name"),
	"aws_lambda_function_url":                   owner("function_name"),
	"aws_lambda_provisioned_concurrency_config": owner("function_name"),
	"aws_lambda_layer_version":                  consumer,
	"aws_lambda_code_signing_config":            consumer,
	"aws_sqs_queue_policy":                      {Owner: []string{"queue_url"}, Silent: true},
	"aws_sqs_queue_redrive_policy":              owner("queue_url"),
	"aws_sns_topic_policy":                      {Owner: []string{"arn"}, Silent: true},
	"aws_sns_topic_subscription":                owner("topic_arn"),
	"aws_api_gateway_account":                   {Silent: true},
	"aws_api_gateway_base_path_mapping":         owner("domain_name"),
	"aws_api_gateway_deployment":                restAPI,
	"aws_api_gateway_integration":               restAPI,
	"aws_api_gateway_integration_response":      restAPI,
	"aws_api_gateway_method":                    restAPI,
	"aws_api_gateway_method_response":           restAPI,
	"aws_api_gateway_method_settings":           restAPI,
	"aws_api_gateway_resource":                  restAPI,
	"aws_api_gateway_stage":                     restAPI,
	"aws_api_gateway_authorizer":                restAPI,
	"aws_apigatewayv2_api_mapping":              owner("domain_name"),
	"aws_apigatewayv2_authorizer":               httpAPI,
	"aws_apigatewayv2_deployment":               httpAPI,
	"aws_apigatewayv2_integration":              httpAPI,
	"aws_apigatewayv2_route":                    httpAPI,
	"aws_apigatewayv2_stage":                    httpAPI,
	"aws_route53_record":                        owner("zone_id"),
	"aws_route53_zone_association":              owner("zone_id"),
	"aws_acm_certificate_validation":            owner("certificate_arn"),
	"aws_cloudfront_origin_access_identity":     consumer,
	"aws_cloudfront_origin_access_control":      consumer,
	"aws_cloudfront_cache_policy":               consumer,
	"aws_cloudfront_function":                   consumer,
	"aws_cloudfront_response_headers_policy":    consumer,
	"aws_wafv2_web_acl_association":             owner("web_acl_arn"),
	"aws_wafv2_web_acl_logging_configuration":   owner("resource_arn"),
	"aws_kms_alias":                             owner("target_key_id"),
	"aws_kms_key_policy":                        {Owner: []string{"key_id"}, Silent: true},
	"aws_kms_grant":                             {Owner: []string{"key_id"}, Silent: true},
	"aws_secretsmanager_secret_version":         {Owner: []string{"secret_id"}, Silent: true},
	"aws_secretsmanager_secret_policy":          {Owner: []string{"secret_arn"}, Silent: true},
	"aws_secretsmanager_secret_rotation":        owner("secret_id"),
	"aws_cognito_user_pool_client":              owner("user_pool_id"),
	"aws_cognito_user_pool_domain":              owner("user_pool_id"),
	"aws_config_configuration_recorder_status":  owner("name"),
	"aws_backup_selection":                      owner("plan_id"),
}

// utilities are providers and resources that support a run rather than exist in
// the architecture.
var utilities = []string{"time_", "null_resource", "random_", "terraform_data", "local_", "tls_", "archive_", "template_"}

// WiringFor returns how a resource type folds. Unlisted AWS types are handled by
// OwnedBy, which only applies once the referenced types are known.
func WiringFor(kind string) (Wiring, bool) {
	if w, ok := wiring[kind]; ok && (len(w.Owner) > 0 || w.Consumer || w.Silent) {
		return w, true
	}
	if strings.HasPrefix(kind, "aws_s3_bucket_") {
		return owner("bucket"), true
	}
	if Utility(kind) {
		return Wiring{Consumer: true, Silent: true}, true
	}
	return Wiring{}, false
}

// Utility reports whether a type never appears in the cloud account.
func Utility(kind string) bool {
	for _, prefix := range utilities {
		if strings.HasPrefix(kind, prefix) {
			return true
		}
	}
	return false
}

// Joins reports whether an uncatalogued AWS type exists to connect others, going
// by its name. Such a type folds into the thing it is most closely named after.
func Joins(kind string) bool {
	if _, known := AWS[kind]; known || !strings.HasPrefix(kind, "aws_") {
		return false
	}
	for _, suffix := range []string{"_attachment", "_association", "_assignment", "_membership", "_subscription", "_status"} {
		if strings.HasSuffix(kind, suffix) {
			return true
		}
	}
	return false
}

// OwnedBy reports whether an uncatalogued type extends another by name, as
// aws_s3_bucket_versioning extends aws_s3_bucket.
func OwnedBy(kind, parent string) bool {
	if _, known := AWS[kind]; known {
		return false
	}
	return strings.HasPrefix(parent, "aws_") && strings.HasPrefix(kind, parent+"_")
}
