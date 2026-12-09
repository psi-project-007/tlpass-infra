package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

const logRetentionDays = 7

// logRetention sets a default retention on any log group that has none.
type logRetention struct{}

func (*logRetention) Visit(node constructs.IConstruct) {
	if lg, ok := node.(awslogs.CfnLogGroup); ok && lg.RetentionInDays() == nil {
		lg.SetRetentionInDays(jsii.Number(logRetentionDays))
	}
}
