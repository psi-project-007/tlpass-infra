package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscognito"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/jsii-runtime-go"
)

// Delete my account (TLP-011, TPASS-158): a signed-in route.
func init() {
	protectedRoutes = append(protectedRoutes, route{method: awsapigatewayv2.HttpMethod_DELETE, path: "/account"})
}

// allowAccountDelete lets the API function delete a user from this pool. Its table access
// (GrantReadWriteData) already covers Query and BatchWriteItem, and the reset timer delete
// comes with the lost MFA device grants.
func allowAccountDelete(api awslambda.Function, pool awscognito.UserPool) {
	api.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("cognito-idp:AdminDeleteUser"),
		Resources: jsii.Strings(*pool.UserPoolArn()),
	}))
}
