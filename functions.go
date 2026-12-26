package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscognito"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsdynamodb"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsevents"
	"github.com/aws/aws-cdk-go/awscdk/v2/awseventstargets"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/jsii-runtime-go"
)

// reservedConcurrency caps each function so a flood queues instead of scaling into cost.
const reservedConcurrency = 10

type functions struct {
	api      awslambda.Function
	triggers awslambda.Function
	cleanup  awslambda.Function
}

// apiDist is where the tlpass-api build puts one folder per function, each holding
// a bootstrap binary. CI checks out tlpass-api and sets TLPASS_API_DIST.
func apiDist() string {
	if dir := os.Getenv("TLPASS_API_DIST"); dir != "" {
		return dir
	}
	return filepath.Join("..", "tlpass-api", "dist")
}

func newFunction(stack awscdk.Stack, id, name, folder string, env map[string]*string, concurrency float64) awslambda.Function {
	logs := awslogs.NewLogGroup(stack, jsii.String(id+"Logs"), &awslogs.LogGroupProps{
		LogGroupName:  jsii.String("/aws/lambda/" + name),
		Retention:     awslogs.RetentionDays_ONE_WEEK,
		RemovalPolicy: awscdk.RemovalPolicy_DESTROY,
	})

	return awslambda.NewFunction(stack, jsii.String(id), &awslambda.FunctionProps{
		FunctionName:                 jsii.String(name),
		Runtime:                      awslambda.Runtime_PROVIDED_AL2023(),
		Architecture:                 awslambda.Architecture_ARM_64(),
		Handler:                      jsii.String("bootstrap"),
		Code:                         awslambda.Code_FromAsset(jsii.String(filepath.Join(apiDist(), folder)), nil),
		MemorySize:                   jsii.Number(128),
		Timeout:                      awscdk.Duration_Seconds(jsii.Number(10)),
		ReservedConcurrentExecutions: jsii.Number(concurrency),
		Environment:                  &env,
		LogGroup:                     logs,
	})
}

func newFunctions(stack awscdk.Stack, name string, cfg EnvConfig, table awsdynamodb.Table) functions {
	env := map[string]*string{"TABLE_NAME": table.TableName()}
	mailEnv := map[string]*string{"TABLE_NAME": table.TableName()}
	if cfg.BrevoKeyParam != "" && cfg.MailFrom != "" {
		mailEnv["BREVO_KEY_PARAM"] = jsii.String(cfg.BrevoKeyParam)
		mailEnv["MAIL_FROM"] = jsii.String(cfg.MailFrom)
	}
	// Both code senders keep .test codes in the test inbox only where it is on (dev);
	// elsewhere those codes are dropped (TPASS-125).
	if cfg.TestInbox {
		mailEnv["TEST_MAILBOX"] = jsii.String("on")
	}
	apiEnv := map[string]*string{}
	for k, v := range mailEnv {
		apiEnv[k] = v
	}

	api := newFunction(stack, "ApiFunction", name+"-api", "api", apiEnv, reservedConcurrency)
	table.GrantReadWriteData(api)

	triggerEnv := map[string]*string{}
	for k, v := range mailEnv {
		triggerEnv[k] = v
	}
	if cfg.TurnstileSecretParam != "" {
		triggerEnv["TURNSTILE_SECRET_PARAM"] = jsii.String(cfg.TurnstileSecretParam)
	}
	// The pre-signup trigger only puts the sign-up records and the first code (TPASS-122,
	// TPASS-126). The authentication triggers read and update the sign-in lockout on the
	// profile record and put the lock notice in the test inbox (TPASS-139).
	triggers := newFunction(stack, "TriggersFunction", name+"-triggers", "triggers", triggerEnv, reservedConcurrency)
	table.Grant(triggers, jsii.String("dynamodb:PutItem"), jsii.String("dynamodb:GetItem"), jsii.String("dynamodb:UpdateItem"))

	// Both send codes, so both read the Brevo key, and only that parameter (TPASS-125).
	if _, ok := mailEnv["BREVO_KEY_PARAM"]; ok {
		read := readParam(stack, cfg.BrevoKeyParam)
		api.AddToRolePolicy(read)
		triggers.AddToRolePolicy(read)
	}

	// Only the pre-authentication trigger checks Turnstile tokens (TPASS-140).
	if cfg.TurnstileSecretParam != "" {
		triggers.AddToRolePolicy(readParam(stack, cfg.TurnstileSecretParam))
	}

	// The daily cleanup of unverified accounts (TPASS-128) runs the triggers binary as its
	// own function, because the trigger cannot be given the pool id of the pool it is attached to.
	cleanup := newFunction(stack, "CleanupFunction", name+"-cleanup", "triggers", env, 1)
	// It claims each account (GetItem, UpdateItem) before deleting it (TPASS-128).
	table.Grant(cleanup, jsii.String("dynamodb:Query"), jsii.String("dynamodb:GetItem"),
		jsii.String("dynamodb:UpdateItem"), jsii.String("dynamodb:DeleteItem"))
	cleanup.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("dynamodb:Query"),
		Resources: jsii.Strings(*table.TableArn() + "/index/GSI1"),
	}))

	return functions{api: api, triggers: triggers, cleanup: cleanup}
}

// scheduleCleanup gives the cleanup the pool id and permission to delete its users, and
// runs it once a day (TLP-002 AC5).
func scheduleCleanup(stack awscdk.Stack, cleanup awslambda.Function, pool awscognito.UserPool) {
	cleanup.AddEnvironment(jsii.String("USER_POOL_ID"), pool.UserPoolId(), nil)
	cleanup.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("cognito-idp:AdminDeleteUser"),
		Resources: jsii.Strings(*pool.UserPoolArn()),
	}))
	rule := awsevents.NewRule(stack, jsii.String("CleanupSchedule"), &awsevents.RuleProps{
		Description: jsii.String("Delete accounts still unverified after 15 days (TLP-002)"),
		Schedule:    awsevents.Schedule_Cron(&awsevents.CronOptions{Hour: jsii.String("3"), Minute: jsii.String("0")}),
	})
	rule.AddTarget(awseventstargets.NewLambdaFunction(cleanup, nil))
}

// readParam allows ssm:GetParameter on one parameter of the stack's account and region.
func readParam(stack awscdk.Stack, param string) awsiam.PolicyStatement {
	return awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions: jsii.Strings("ssm:GetParameter"),
		Resources: jsii.Strings(*awscdk.Stack_Of(stack).FormatArn(&awscdk.ArnComponents{
			Service: jsii.String("ssm"), Resource: jsii.String("parameter"),
			ResourceName: jsii.String(strings.TrimPrefix(param, "/")),
		})),
	})
}
