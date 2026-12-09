package main

import (
	"os"
	"path/filepath"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsdynamodb"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/jsii-runtime-go"
)

// reservedConcurrency caps each function so a flood queues instead of scaling into cost.
const reservedConcurrency = 10

type functions struct {
	api      awslambda.Function
	triggers awslambda.Function
}

// apiDist is where the tlpass-api build puts one folder per function, each holding
// a bootstrap binary. CI checks out tlpass-api and sets TLPASS_API_DIST.
func apiDist() string {
	if dir := os.Getenv("TLPASS_API_DIST"); dir != "" {
		return dir
	}
	return filepath.Join("..", "tlpass-api", "dist")
}

func newFunction(stack awscdk.Stack, id, name, folder string, env map[string]*string) awslambda.Function {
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
		ReservedConcurrentExecutions: jsii.Number(reservedConcurrency),
		Environment:                  &env,
		LogGroup:                     logs,
	})
}

func newFunctions(stack awscdk.Stack, name string, table awsdynamodb.Table) functions {
	env := map[string]*string{"TABLE_NAME": table.TableName()}

	api := newFunction(stack, "ApiFunction", name+"-api", "api", env)
	table.GrantReadWriteData(api)

	// The pre-signup trigger only puts the sign-up records (TPASS-122).
	triggers := newFunction(stack, "TriggersFunction", name+"-triggers", "triggers", env)
	table.Grant(triggers, jsii.String("dynamodb:PutItem"))

	return functions{api: api, triggers: triggers}
}
