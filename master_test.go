package main

import (
	"testing"

	"github.com/aws/aws-cdk-go/awscdk/v2/assertions"
	"github.com/aws/jsii-runtime-go"
)

// TPASS-145: both change routes need a Cognito token; the API function gets the pool id and
// may set passwords in that pool only. The fault switch is on only with the test inbox.
func TestMasterPasswordChange(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	for _, key := range []string{"PUT /profile/master-password", "POST /profile/master-password/promote"} {
		template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{"RouteKey": key, "AuthorizationType": "JWT"})
	}
	poolRef := obj{"Ref": assertions.Match_StringLikeRegexp(jsii.String("^UserPool"))}
	template.HasResourceProperties(jsii.String("AWS::Lambda::Function"), obj{
		"FunctionName": "tlpass-dev-api", "Environment": obj{"Variables": obj{"USER_POOL_ID": poolRef}},
	})
	template.HasResourceProperties(jsii.String("AWS::IAM::Policy"), obj{
		"PolicyName": assertions.Match_StringLikeRegexp(jsii.String("^ApiFunctionServiceRoleDefaultPolicy")),
		"PolicyDocument": obj{"Statement": assertions.Match_ArrayWith(&[]interface{}{obj{
			"Action": "cognito-idp:AdminSetUserPassword", "Effect": "Allow",
			"Resource": obj{"Fn::GetAtt": assertions.Match_ArrayWith(&[]interface{}{assertions.Match_StringLikeRegexp(jsii.String("^UserPool"))})},
		}})},
	})
	template.ResourcePropertiesCountIs(jsii.String("AWS::Lambda::Function"),
		obj{"Environment": obj{"Variables": obj{"FAULT_AFTER_COGNITO": "on"}}}, jsii.Number(0))

	dev := assertions.Template_FromStack(devStackWith(t, obj{"testInbox": true}), nil)
	dev.HasResourceProperties(jsii.String("AWS::Lambda::Function"), obj{
		"FunctionName": "tlpass-dev-api", "Environment": obj{"Variables": obj{"FAULT_AFTER_COGNITO": "on"}},
	})
}
