package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscognito"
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
	fns := newFunctions(stack, name, cfg, table)
	pool, client, signin := newUserPool(stack, name, fns.triggers, removal)
	// The sign-in proxy forwards with the signin client's secret (DEC-037). CDK reads the
	// secret at deploy time; it never appears in the template.
	fns.api.AddEnvironment(jsii.String("USER_POOL_CLIENT_ID"), signin.UserPoolClientId(), nil)
	fns.api.AddEnvironment(jsii.String("USER_POOL_CLIENT_SECRET"), signin.UserPoolClientSecret().UnsafeUnwrap(), nil)
	scheduleCleanup(stack, fns.cleanup, pool)
	allowPasswordChange(fns.api, pool, cfg)
	site := newWeb(stack, name, cfg)
	allowMFAReset(stack, name, fns.api, pool, cfg, site.url)
	api := newHttpAPI(stack, name, append([]string{site.url}, cfg.CorsOrigins...), cfg, pool, []awscognito.IUserPoolClient{client, signin}, fns.api)
	if env == "dev" {
		// Prod will deploy from a release tag with its own role (DEC-026).
		newWebDeployRole(stack, name, cfg, site, table)
	}

	out := func(id, value string) {
		awscdk.NewCfnOutput(stack, jsii.String(id), &awscdk.CfnOutputProps{Value: jsii.String(value)})
	}
	out("ApiUrl", *api.ApiEndpoint())
	out("UserPoolId", *pool.UserPoolId())
	// A portal built before the sign-in proxy reads UserPoolClientId; one built after reads
	// SigninClientId, so either can be deployed while both clients exist (DEC-037).
	out("UserPoolClientId", *client.UserPoolClientId())
	out("SigninClientId", *signin.UserPoolClientId())
	out("TableName", *table.TableName())
	out("AppUrl", site.url)
	out("AppBucket", *site.bucket.BucketName())
	out("DistributionId", *site.distribution.DistributionId())

	return stack
}
