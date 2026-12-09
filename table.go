package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsdynamodb"
	"github.com/aws/jsii-runtime-go"
)

func stringKey(name string) *awsdynamodb.Attribute {
	return &awsdynamodb.Attribute{Name: jsii.String(name), Type: awsdynamodb.AttributeType_STRING}
}

// newTable creates the single TLPass table: provisioned (free tier), LSI1 on updatedAt
// for sync, sparse GSI1 for unverified profiles, and one TTL attribute named ttl.
func newTable(stack awscdk.Stack, name string, cfg EnvConfig, removal awscdk.RemovalPolicy) awsdynamodb.Table {
	table := awsdynamodb.NewTable(stack, jsii.String("Table"), &awsdynamodb.TableProps{
		TableName:           jsii.String(name),
		PartitionKey:        stringKey("PK"),
		SortKey:             stringKey("SK"),
		BillingMode:         awsdynamodb.BillingMode_PROVISIONED,
		ReadCapacity:        jsii.Number(cfg.TableRead),
		WriteCapacity:       jsii.Number(cfg.TableWrite),
		TimeToLiveAttribute: jsii.String("ttl"),
		RemovalPolicy:       removal,
	})

	// An LSI can only be created with the table.
	table.AddLocalSecondaryIndex(&awsdynamodb.LocalSecondaryIndexProps{
		IndexName: jsii.String("LSI1"),
		SortKey:   stringKey("updatedAt"),
	})

	table.AddGlobalSecondaryIndex(&awsdynamodb.GlobalSecondaryIndexProps{
		IndexName:     jsii.String("GSI1"),
		PartitionKey:  stringKey("GSI1PK"),
		SortKey:       stringKey("GSI1SK"),
		ReadCapacity:  jsii.Number(cfg.GsiRead),
		WriteCapacity: jsii.Number(cfg.GsiWrite),
	})

	return table
}
