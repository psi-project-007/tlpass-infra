package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscognito"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsscheduler"
	"github.com/aws/jsii-runtime-go"
)

// The lost MFA device routes (TLP-008, TPASS-148, TPASS-150). The two public routes are
// throttled hard: each one proves a password with Cognito.
func init() {
	publicRoutes = append(publicRoutes,
		route{method: awsapigatewayv2.HttpMethod_POST, path: "/mfa/reset", rate: 2, burst: 5},
		route{method: awsapigatewayv2.HttpMethod_POST, path: "/reset/cancel", rate: 2, burst: 5},
	)
	protectedRoutes = append(protectedRoutes,
		route{method: awsapigatewayv2.HttpMethod_DELETE, path: "/profile/pending-reset"},
	)
}

// allowMFAReset sets up the lost MFA device paths (TLP-008):
//   - a server-side app client, the only one meant for ADMIN_USER_PASSWORD_AUTH, with no
//     secret and never given to the portal (it is not a stack output);
//   - a schedule group for the one-time reset timers (TPASS-149) and a role that EventBridge
//     Scheduler uses to invoke only the API function;
//   - the API function's leave to prove a password, turn off a TOTP device and read a user's
//     email in this pool, and to create and delete timers in that group only.
//
// The function's own ARN and the role's ARN are passed as built strings, so the function
// does not depend on the role that depends on it.
func allowMFAReset(stack awscdk.Stack, name string, api awslambda.Function, pool awscognito.UserPool, cfg EnvConfig, portal string) {
	server := pool.AddClient(jsii.String("ServerClient"), &awscognito.UserPoolClientOptions{
		UserPoolClientName:         jsii.String(name + "-server"),
		AuthFlows:                  &awscognito.AuthFlow{AdminUserPassword: jsii.Bool(true)},
		GenerateSecret:             jsii.Bool(false),
		DisableOAuth:               jsii.Bool(true),
		PreventUserExistenceErrors: jsii.Bool(true),
	})

	group := name + "-resets"
	awsscheduler.NewCfnScheduleGroup(stack, jsii.String("ResetSchedules"), &awsscheduler.CfnScheduleGroupProps{Name: jsii.String(group)})
	roleName := name + "-reset-scheduler"
	apiArn := awscdk.Stack_Of(stack).FormatArn(&awscdk.ArnComponents{
		Service: jsii.String("lambda"), Resource: jsii.String("function"), ResourceName: jsii.String(name + "-api"),
		ArnFormat: awscdk.ArnFormat_COLON_RESOURCE_NAME,
	})
	roleArn := awscdk.Stack_Of(stack).FormatArn(&awscdk.ArnComponents{
		Service: jsii.String("iam"), Region: jsii.String(""), Resource: jsii.String("role"), ResourceName: jsii.String(roleName),
	})
	role := awsiam.NewRole(stack, jsii.String("ResetSchedulerRole"), &awsiam.RoleProps{
		RoleName: jsii.String(roleName),
		AssumedBy: awsiam.NewServicePrincipal(jsii.String("scheduler.amazonaws.com"), &awsiam.ServicePrincipalOpts{
			Conditions: &map[string]interface{}{"StringEquals": map[string]interface{}{"aws:SourceAccount": cfg.Account}},
		}),
		Description: jsii.String("EventBridge Scheduler invokes the API function when a timed reset is due (TLP-008)"),
	})
	role.AddToPolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("lambda:InvokeFunction"),
		Resources: jsii.Strings(*api.FunctionArn()),
	}))

	api.AddEnvironment(jsii.String("SERVER_CLIENT_ID"), server.UserPoolClientId(), nil)
	api.AddEnvironment(jsii.String("RESET_SCHEDULE_GROUP"), jsii.String(group), nil)
	api.AddEnvironment(jsii.String("RESET_TARGET_ARN"), apiArn, nil)
	api.AddEnvironment(jsii.String("RESET_ROLE_ARN"), roleArn, nil)
	api.AddEnvironment(jsii.String("PORTAL_URL"), jsii.String(portal), nil)
	if cfg.TestInbox && cfg.ResetWait != "" {
		api.AddEnvironment(jsii.String("RESET_WAIT"), jsii.String(cfg.ResetWait), nil)
	}

	api.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		// AdminDeleteSoftwareToken removes a lost TOTP device (TPASS-148); AdminSetUserMFAPreference can go once api main no longer calls it.
		Actions:   jsii.Strings("cognito-idp:AdminInitiateAuth", "cognito-idp:AdminSetUserMFAPreference", "cognito-idp:AdminGetUser", "cognito-idp:AdminDeleteSoftwareToken"),
		Resources: jsii.Strings(*pool.UserPoolArn()),
	}))
	api.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions: jsii.Strings("scheduler:CreateSchedule", "scheduler:DeleteSchedule"),
		Resources: jsii.Strings(*awscdk.Stack_Of(stack).FormatArn(&awscdk.ArnComponents{
			Service: jsii.String("scheduler"), Resource: jsii.String("schedule"), ResourceName: jsii.String(group + "/*"),
		})),
	}))
	api.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:    jsii.Strings("iam:PassRole"),
		Resources:  jsii.Strings(*roleArn),
		Conditions: &map[string]interface{}{"StringEquals": map[string]interface{}{"iam:PassedToService": "scheduler.amazonaws.com"}},
	}))
}
