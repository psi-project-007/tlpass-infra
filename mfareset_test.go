package main

import (
	"testing"

	"github.com/aws/aws-cdk-go/awscdk/v2/assertions"
	"github.com/aws/jsii-runtime-go"
)

// TPASS-148, TPASS-149, TPASS-150: the public reset routes are throttled on their own, the
// server-side client is the only one with admin password sign-in besides the web client's
// existing flags, timers live in the stack's group, the scheduler role may invoke only the
// API function, and the dev wait applies only with the test inbox.
func TestMFAReset(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	for _, key := range []string{"POST /mfa/reset", "POST /reset/cancel"} {
		template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{"RouteKey": key, "AuthorizationType": "NONE"})
		template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Stage"), obj{"RouteSettings": obj{
			key: obj{"ThrottlingRateLimit": 2, "ThrottlingBurstLimit": 5},
		}})
	}
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{"RouteKey": "DELETE /profile/pending-reset", "AuthorizationType": "JWT"})
	template.HasResourceProperties(jsii.String("AWS::Cognito::UserPoolClient"), obj{
		"ClientName": "tlpass-dev-server", "ExplicitAuthFlows": []interface{}{"ALLOW_ADMIN_USER_PASSWORD_AUTH", "ALLOW_REFRESH_TOKEN_AUTH"},
		"GenerateSecret": false,
	})
	template.HasResourceProperties(jsii.String("AWS::Scheduler::ScheduleGroup"), obj{"Name": "tlpass-dev-resets"})
	template.HasResourceProperties(jsii.String("AWS::IAM::Role"), obj{
		"RoleName": "tlpass-dev-reset-scheduler",
		"AssumeRolePolicyDocument": obj{"Statement": []interface{}{obj{
			"Action": "sts:AssumeRole", "Effect": "Allow", "Principal": obj{"Service": "scheduler.amazonaws.com"},
			"Condition": obj{"StringEquals": obj{"aws:SourceAccount": assertions.Match_AnyValue()}},
		}}},
	})
	template.HasResourceProperties(jsii.String("AWS::IAM::Policy"), obj{
		"PolicyName": assertions.Match_StringLikeRegexp(jsii.String("^ResetSchedulerRoleDefaultPolicy")),
		"PolicyDocument": obj{"Statement": []interface{}{obj{
			"Action": "lambda:InvokeFunction", "Effect": "Allow",
			"Resource": obj{"Fn::GetAtt": assertions.Match_ArrayWith(&[]interface{}{assertions.Match_StringLikeRegexp(jsii.String("^ApiFunction"))})},
		}}},
	})
	template.HasResourceProperties(jsii.String("AWS::IAM::Policy"), obj{
		"PolicyName": assertions.Match_StringLikeRegexp(jsii.String("^ApiFunctionServiceRoleDefaultPolicy")),
		"PolicyDocument": obj{"Statement": assertions.Match_ArrayWith(&[]interface{}{
			obj{"Action": []interface{}{"cognito-idp:AdminInitiateAuth", "cognito-idp:AdminSetUserMFAPreference", "cognito-idp:AdminGetUser", "cognito-idp:AdminDeleteSoftwareToken"},
				"Effect": "Allow", "Resource": assertions.Match_AnyValue()},
			obj{"Action": []interface{}{"scheduler:CreateSchedule", "scheduler:DeleteSchedule"}, "Effect": "Allow",
				"Resource": obj{"Fn::Join": assertions.Match_ArrayWith(&[]interface{}{assertions.Match_ArrayWith(&[]interface{}{assertions.Match_StringLikeRegexp(jsii.String(`:schedule/tlpass-dev-resets/\*$`))})})}},
			obj{"Action": "iam:PassRole", "Effect": "Allow", "Resource": assertions.Match_AnyValue(),
				"Condition": obj{"StringEquals": obj{"iam:PassedToService": "scheduler.amazonaws.com"}}},
		})},
	})
	template.HasResourceProperties(jsii.String("AWS::Lambda::Function"), obj{
		"FunctionName": "tlpass-dev-api", "Environment": obj{"Variables": obj{
			"SERVER_CLIENT_ID":     obj{"Ref": assertions.Match_StringLikeRegexp(jsii.String("^UserPoolServerClient"))},
			"RESET_SCHEDULE_GROUP": "tlpass-dev-resets",
			"RESET_TARGET_ARN":     assertions.Match_AnyValue(),
			"RESET_ROLE_ARN":       assertions.Match_AnyValue(),
			"PORTAL_URL":           assertions.Match_AnyValue(),
		}},
	})
	template.ResourcePropertiesCountIs(jsii.String("AWS::Lambda::Function"),
		obj{"Environment": obj{"Variables": obj{"RESET_WAIT": assertions.Match_AnyValue()}}}, jsii.Number(0))

	dev := assertions.Template_FromStack(devStackWith(t, obj{"testInbox": true, "resetWait": "2m"}), nil)
	dev.HasResourceProperties(jsii.String("AWS::Lambda::Function"), obj{
		"FunctionName": "tlpass-dev-api", "Environment": obj{"Variables": obj{"RESET_WAIT": "2m"}},
	})
	prodLike := assertions.Template_FromStack(devStackWith(t, obj{"testInbox": false, "resetWait": "2m"}), nil)
	prodLike.ResourcePropertiesCountIs(jsii.String("AWS::Lambda::Function"),
		obj{"Environment": obj{"Variables": obj{"RESET_WAIT": assertions.Match_AnyValue()}}}, jsii.Number(0))
}
