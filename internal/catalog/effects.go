package catalog

import "strings"

// Effect says what a resource changes the behaviour of, besides whatever refers
// to it. A security group rule refers to its group, so following references alone
// would find that nothing depends on the rule.
type Effect struct {
	// On lists the attributes that name the affected resource.
	On []string
	// Relay means that the resource passes on changes to the other things it
	// names: a policy attachment passes a changed policy on to its role. Without
	// it, only a change to the resource itself counts. A bucket policy that names
	// a role does not make the bucket depend on that role.
	Relay bool
}

func on(attributes ...string) Effect    { return Effect{On: attributes} }
func relay(attributes ...string) Effect { return Effect{On: attributes, Relay: true} }

var effects = map[string]Effect{
	"aws_security_group_rule":                            on("security_group_id"),
	"aws_vpc_security_group_ingress_rule":                on("security_group_id"),
	"aws_vpc_security_group_egress_rule":                 on("security_group_id"),
	"aws_network_interface_sg_attachment":                relay("network_interface_id"),
	"aws_iam_role_policy":                                relay("role"),
	"aws_iam_role_policy_attachment":                     relay("role"),
	"aws_iam_role_policies_exclusive":                    on("role_name"),
	"aws_iam_role_policy_attachments_exclusive":          relay("role_name"),
	"aws_iam_policy_attachment":                          relay("roles", "users", "groups"),
	"aws_iam_user_policy":                                relay("user"),
	"aws_iam_user_policy_attachment":                     relay("user"),
	"aws_iam_group_policy":                               relay("group"),
	"aws_iam_group_policy_attachment":                    relay("group"),
	"aws_iam_user_group_membership":                      relay("user"),
	"aws_iam_group_membership":                           relay("users"),
	"aws_s3_bucket_policy":                               on("bucket"),
	"aws_s3_bucket_acl":                                  on("bucket"),
	"aws_s3_bucket_public_access_block":                  on("bucket"),
	"aws_s3_bucket_ownership_controls":                   on("bucket"),
	"aws_s3_bucket_server_side_encryption_configuration": relay("bucket"),
	"aws_s3_bucket_versioning":                           on("bucket"),
	"aws_s3_bucket_lifecycle_configuration":              on("bucket"),
	"aws_s3_bucket_cors_configuration":                   on("bucket"),
	"aws_s3_bucket_website_configuration":                on("bucket"),
	"aws_s3_bucket_object_lock_configuration":            on("bucket"),
	"aws_s3_bucket_replication_configuration":            on("bucket"),
	"aws_kms_key_policy":                                 on("key_id"),
	"aws_kms_grant":                                      on("key_id"),
	"aws_secretsmanager_secret_version":                  relay("secret_id"),
	"aws_secretsmanager_secret_policy":                   on("secret_arn"),
	"aws_secretsmanager_secret_rotation":                 on("secret_id"),
	"aws_sqs_queue_policy":                               on("queue_url"),
	"aws_sqs_queue_redrive_policy":                       on("queue_url"),
	"aws_sns_topic_policy":                               on("arn"),
	"aws_sns_topic_subscription":                         relay("endpoint"),
	"aws_lambda_permission":                              on("function_name"),
	"aws_lambda_event_source_mapping":                    relay("function_name"),
	"aws_cloudwatch_event_target":                        relay("rule"),
	"aws_lb_listener":                                    relay("load_balancer_arn"),
	"aws_lb_listener_rule":                               relay("listener_arn"),
	"aws_lb_listener_certificate":                        relay("listener_arn"),
	"aws_lb_target_group_attachment":                     relay("target_group_arn"),
	"aws_alb_listener":                                   relay("load_balancer_arn"),
	"aws_alb_listener_rule":                              relay("listener_arn"),
	"aws_alb_target_group_attachment":                    relay("target_group_arn"),
	"aws_autoscaling_attachment":                         relay("lb_target_group_arn", "alb_target_group_arn", "elb"),
	"aws_autoscaling_policy":                             on("autoscaling_group_name"),
	"aws_autoscaling_schedule":                           on("autoscaling_group_name"),
	"aws_autoscaling_lifecycle_hook":                     on("autoscaling_group_name"),
	"aws_appautoscaling_target":                          on("resource_id"),
	"aws_appautoscaling_policy":                          on("resource_id"),
	"aws_appautoscaling_scheduled_action":                on("resource_id"),
	"aws_route":                                          relay("route_table_id"),
	"aws_route_table_association":                        relay("subnet_id", "gateway_id"),
	"aws_main_route_table_association":                   relay("vpc_id"),
	"aws_vpn_gateway_route_propagation":                  relay("route_table_id"),
	"aws_vpc_endpoint_route_table_association":           relay("route_table_id"),
	"aws_vpc_dhcp_options_association":                   relay("vpc_id"),
	"aws_vpc_ipv4_cidr_block_association":                on("vpc_id"),
	"aws_internet_gateway_attachment":                    on("vpc_id"),
	"aws_network_acl":                                    on("subnet_ids"),
	"aws_network_acl_association":                        relay("subnet_id"),
	"aws_network_acl_rule":                               on("network_acl_id"),
	"aws_eip_association":                                relay("instance_id", "network_interface_id"),
	"aws_volume_attachment":                              relay("instance_id"),
	"aws_vpc_endpoint":                                   on("route_table_ids"),
	"aws_vpc_endpoint_policy":                            on("vpc_endpoint_id"),
	"aws_ec2_transit_gateway_route":                      relay("transit_gateway_route_table_id"),
	"aws_ec2_transit_gateway_route_table_propagation":    relay("transit_gateway_route_table_id"),
	"aws_ec2_transit_gateway_route_table_association":    relay("transit_gateway_attachment_id"),
	"aws_ecr_repository_policy":                          on("repository"),
	"aws_dynamodb_resource_policy":                       on("resource_arn"),
	"aws_kinesis_resource_policy":                        on("resource_arn"),
	"aws_opensearch_domain_policy":                       on("domain_name"),
	"aws_elasticsearch_domain_policy":                    on("domain_name"),
	"aws_backup_vault_policy":                            on("backup_vault_name"),
	"aws_efs_mount_target":                               on("file_system_id"),
	"aws_efs_file_system_policy":                         on("file_system_id"),
	"aws_wafv2_web_acl_association":                      relay("resource_arn"),
	"aws_db_instance_role_association":                   relay("db_instance_identifier"),
	"aws_rds_cluster_role_association":                   relay("db_cluster_identifier"),
	"aws_ecs_cluster_capacity_providers":                 relay("cluster_name"),
	"aws_api_gateway_base_path_mapping":                  relay("domain_name"),
	"aws_apigatewayv2_api_mapping":                       relay("domain_name"),
}

// EffectOf returns what a type changes the behaviour of. The second result is
// false for a resource that only matters to the things that refer to it.
func EffectOf(kind string) (Effect, bool) {
	if effect, ok := effects[kind]; ok {
		return effect, true
	}
	// Routes, methods, integrations and stages are the API they belong to.
	if w, ok := wiring[kind]; ok && len(w.Owner) == 1 && (w.Owner[0] == "rest_api_id" || w.Owner[0] == "api_id") {
		return Effect{On: w.Owner, Relay: true}, true
	}
	// An unlisted attachment carries what it attaches; graph finds its target.
	return Effect{Relay: true}, Joins(kind)
}

// Managed reports whether an address names something Terraform manages rather
// than a data source it only reads.
func Managed(address string) bool {
	for strings.HasPrefix(address, "module.") {
		// Module names are single words, and one of them may be "data".
		_, rest, ok := strings.Cut(strings.TrimPrefix(address, "module."), ".")
		if !ok {
			return true
		}
		address = rest
	}
	return !strings.HasPrefix(address, "data.")
}

// Extends reports whether an AWS type without an entry above exists to act on
// another resource, going by its name.
func Extends(kind string) bool {
	return Joins(kind) || strings.HasPrefix(kind, "aws_") && strings.HasSuffix(kind, "_policy")
}
