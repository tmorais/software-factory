// Package aws is the DynamoDB-API intake.Store (spec 278, ADR-0028). It only ever talks to a local
// database: the endpoint is explicit, the key is generated for this machine, and neither the default
// AWS configuration nor a proxy is read (ADR-0014).
package aws

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"syscall"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/tmorais/software-factory/internal/intake"
)

const (
	// DefaultTable holds every intake document.
	DefaultTable = "intake"
	// ServiceHost is the Compose service name of the database.
	ServiceHost = "intake-db"
)

// Config names a local database.
type Config struct {
	Endpoint string // http://intake-db:18080 or a loopback address
	KeyID    string
	Secret   string
	Table    string // empty = DefaultTable
}

// Store implements intake.Store.
type Store struct {
	db    *dynamodb.Client
	table string
}

var _ intake.Store = (*Store)(nil)

func checkEndpoint(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("intake database URL must be a plain http://host:port URL")
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); host != ServiceHost && host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("intake database URL must name %q or a loopback address", ServiceHost)
	}
	return nil
}

// localOnly refuses a connection to a public address, whatever the name resolved to.
func localOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if ip := net.ParseIP(host); err != nil || ip == nil || (!ip.IsLoopback() && !ip.IsPrivate()) {
		return fmt.Errorf("intake database address %s is not local", address)
	}
	return nil
}

// New validates cfg and builds a client. It does not connect.
func New(cfg Config) (*Store, error) {
	if err := checkEndpoint(cfg.Endpoint); err != nil {
		return nil, err
	}
	if cfg.KeyID == "" || cfg.Secret == "" {
		return nil, errors.New("intake database needs FACTORY_INTAKE_DB_KEY_ID and FACTORY_INTAKE_DB_SECRET (make setup)")
	}
	if cfg.Table == "" {
		cfg.Table = DefaultTable
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: localOnly}
	return &Store{table: cfg.Table, db: dynamodb.New(dynamodb.Options{
		Region:       "us-east-1", // part of the request signature only; no AWS endpoint is derived from it
		BaseEndpoint: awssdk.String(cfg.Endpoint),
		Credentials: awssdk.CredentialsProviderFunc(func(context.Context) (awssdk.Credentials, error) {
			return awssdk.Credentials{AccessKeyID: cfg.KeyID, SecretAccessKey: cfg.Secret, Source: "factory-intake"}, nil
		}),
		HTTPClient: &http.Client{
			Timeout:       15 * time.Second,
			Transport:     &http.Transport{Proxy: nil, DialContext: dialer.DialContext, MaxIdleConnsPerHost: 16},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	})}, nil
}

func str(s string) types.AttributeValue { return &types.AttributeValueMemberS{Value: s} }
func num(n int64) types.AttributeValue {
	return &types.AttributeValueMemberN{Value: strconv.FormatInt(n, 10)}
}

// Ensure creates the table when missing and waits until it answers.
func (s *Store) Ensure(ctx context.Context) error {
	attr := func(n string) types.AttributeDefinition {
		return types.AttributeDefinition{AttributeName: awssdk.String(n), AttributeType: types.ScalarAttributeTypeS}
	}
	key := func(n string, t types.KeyType) types.KeySchemaElement {
		return types.KeySchemaElement{AttributeName: awssdk.String(n), KeyType: t}
	}
	_, err := s.db.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:            &s.table,
		BillingMode:          types.BillingModePayPerRequest,
		AttributeDefinitions: []types.AttributeDefinition{attr("pk"), attr("sk")},
		KeySchema:            []types.KeySchemaElement{key("pk", types.KeyTypeHash), key("sk", types.KeyTypeRange)},
	})
	var exists *types.ResourceInUseException
	if err != nil && !errors.As(err, &exists) {
		return fmt.Errorf("create intake table: %w", err)
	}
	return dynamodb.NewTableExistsWaiter(s.db, func(o *dynamodb.TableExistsWaiterOptions) {
		o.MinDelay, o.MaxDelay = 100*time.Millisecond, time.Second
	}).Wait(ctx, &dynamodb.DescribeTableInput{TableName: &s.table}, 30*time.Second)
}

func decode(av map[string]types.AttributeValue) (intake.Item, error) {
	text := func(n string) string {
		if v, ok := av[n].(*types.AttributeValueMemberS); ok {
			return v.Value
		}
		return ""
	}
	v, ok := av["ver"].(*types.AttributeValueMemberN)
	if !ok {
		return intake.Item{}, errors.New("intake item has no version")
	}
	n, err := strconv.ParseInt(v.Value, 10, 64)
	return intake.Item{Partition: text("pk"), ID: text("sk"), Doc: []byte(text("doc")), Version: n}, err
}

// Get implements intake.Store.
func (s *Store) Get(ctx context.Context, partition, id string) (intake.Item, error) {
	out, err := s.db.GetItem(ctx, &dynamodb.GetItemInput{TableName: &s.table, ConsistentRead: awssdk.Bool(true),
		Key: map[string]types.AttributeValue{"pk": str(partition), "sk": str(id)}})
	if err != nil {
		return intake.Item{}, fmt.Errorf("intake get: %w", err)
	}
	if out.Item == nil {
		return intake.Item{}, intake.ErrNotFound
	}
	return decode(out.Item)
}

// List implements intake.Store with a strongly consistent query of the table itself.
func (s *Store) List(ctx context.Context, partition, after string, limit int) ([]intake.Item, error) {
	in := &dynamodb.QueryInput{
		TableName: &s.table, ConsistentRead: awssdk.Bool(true),
		KeyConditionExpression:    awssdk.String("pk = :p"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":p": str(partition)},
	}
	if after != "" {
		in.KeyConditionExpression = awssdk.String("pk = :p AND sk > :s")
		in.ExpressionAttributeValues[":s"] = str(after)
	}
	if limit < 1 || limit > math.MaxInt32 {
		return nil, fmt.Errorf("intake list: limit %d out of range", limit)
	}
	var out []intake.Item
	for left := int32(limit); ; {
		in.Limit = awssdk.Int32(left)
		page, err := s.db.Query(ctx, in)
		if err != nil {
			return nil, fmt.Errorf("intake list: %w", err)
		}
		for _, av := range page.Items {
			it, err := decode(av)
			if err != nil {
				return nil, err
			}
			out = append(out, it)
			left--
		}
		if left <= 0 || len(page.LastEvaluatedKey) == 0 {
			return out, nil
		}
		in.ExclusiveStartKey = page.LastEvaluatedKey
	}
}

// Write implements intake.Store.
func (s *Store) Write(ctx context.Context, items ...intake.Item) error {
	in := &dynamodb.TransactWriteItemsInput{}
	for _, it := range items {
		av := map[string]types.AttributeValue{"pk": str(it.Partition), "sk": str(it.ID), "doc": str(string(it.Doc)), "ver": num(it.Version + 1)}
		put := &types.Put{TableName: &s.table, Item: av, ConditionExpression: awssdk.String("attribute_not_exists(pk)")}
		if it.Version != 0 {
			put.ConditionExpression = awssdk.String("ver = :v")
			put.ExpressionAttributeValues = map[string]types.AttributeValue{":v": num(it.Version)}
		}
		in.TransactItems = append(in.TransactItems, types.TransactWriteItem{Put: put})
	}
	_, err := s.db.TransactWriteItems(ctx, in)
	if err == nil {
		return nil
	}
	if conflict(err) {
		return fmt.Errorf("%w: %w", intake.ErrConflict, err)
	}
	return fmt.Errorf("intake write: %w", err)
}

// conflict reports a lost condition or a transaction conflict; anything else is a real failure.
func conflict(err error) bool {
	var one *types.TransactionConflictException
	var running *types.TransactionInProgressException
	if errors.As(err, &one) || errors.As(err, &running) {
		return true
	}
	var cancelled *types.TransactionCanceledException
	if !errors.As(err, &cancelled) {
		return false
	}
	lost := false
	for _, r := range cancelled.CancellationReasons {
		switch awssdk.ToString(r.Code) {
		case "None", "":
		case "ConditionalCheckFailed", "TransactionConflict":
			lost = true
		default:
			return false
		}
	}
	return lost
}
