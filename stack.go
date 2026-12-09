package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

const region = "eu-central-1"

// NewTlpassStack builds the one stack class, instantiated as tlpass-dev and tlpass-prod.
func NewTlpassStack(scope constructs.Construct, env string) awscdk.Stack {
	cfg := loadEnvConfig(scope, env)
	name := "tlpass-" + env

	stack := awscdk.NewStack(scope, jsii.String(name), &awscdk.StackProps{
		Env: &awscdk.Environment{
			Account: jsii.String(cfg.Account),
			Region:  jsii.String(region),
		},
	})

	// explicitStackTags is on, so StackProps.Tags would tag only the stack.
	// Tags_Of puts them on every resource in the template.
	awscdk.Tags_Of(stack).Add(jsii.String("app"), jsii.String("tlpass"), nil)
	awscdk.Tags_Of(stack).Add(jsii.String("env"), jsii.String(env), nil)
	awscdk.Aspects_Of(stack).Add(&logRetention{}, nil)

	removal := awscdk.RemovalPolicy_RETAIN
	if env == "dev" {
		removal = awscdk.RemovalPolicy_DESTROY
	}

	table := newTable(stack, name, cfg, removal)
	fns := newFunctions(stack, name, table)
	pool, client := newUserPool(stack, name, fns.triggers, removal)
	api := newHttpAPI(stack, name, cfg, pool, client, fns.api)

	out := func(id, value string) {
		awscdk.NewCfnOutput(stack, jsii.String(id), &awscdk.CfnOutputProps{Value: jsii.String(value)})
	}
	out("ApiUrl", *api.ApiEndpoint())
	out("UserPoolId", *pool.UserPoolId())
	out("UserPoolClientId", *client.UserPoolClientId())
	out("TableName", *table.TableName())

	return stack
}
