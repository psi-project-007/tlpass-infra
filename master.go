package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscognito"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/jsii-runtime-go"
)

// The master password change routes (TLP-007, TPASS-145), kept in their own file and added to
// the protected routes here.
func init() {
	protectedRoutes = append(protectedRoutes,
		route{method: awsapigatewayv2.HttpMethod_PUT, path: "/profile/master-password"},
		route{method: awsapigatewayv2.HttpMethod_POST, path: "/profile/master-password/promote"},
	)
}

// allowPasswordChange gives the API function the pool id and leave to set a password in that
// pool only, for the master password change (TLP-007). On a stack with the test inbox (dev),
// FAULT_AFTER_COGNITO turns on the change's fault switch for .test addresses (TPASS-147); a
// stack without it never has the switch.
func allowPasswordChange(api awslambda.Function, pool awscognito.UserPool, cfg EnvConfig) {
	api.AddEnvironment(jsii.String("USER_POOL_ID"), pool.UserPoolId(), nil)
	if cfg.TestInbox {
		api.AddEnvironment(jsii.String("FAULT_AFTER_COGNITO"), jsii.String("on"), nil)
	}
	api.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("cognito-idp:AdminSetUserPassword"),
		Resources: jsii.Strings(*pool.UserPoolArn()),
	}))
}
