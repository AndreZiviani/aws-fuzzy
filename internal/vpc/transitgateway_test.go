package vpc

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
)

// fakeEC2 is an EC2 endpoint on the loopback interface. It answers by Action
// and records the form of every request. No traffic leaves the machine.
type fakeEC2 struct {
	mu       sync.Mutex
	requests []map[string]string
	handlers map[string]func(form map[string]string) (status int, body string)
}

func newFakeEC2(t *testing.T, handlers map[string]func(map[string]string) (int, string)) (*ec2.Client, *fakeEC2) {
	t.Helper()
	f := &fakeEC2{handlers: handlers}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		form := map[string]string{}
		for k, v := range r.PostForm {
			form[k] = v[0]
		}
		f.mu.Lock()
		f.requests = append(f.requests, form)
		f.mu.Unlock()

		h, ok := f.handlers[form["Action"]]
		if !ok {
			http.Error(w, "unexpected action "+form["Action"], http.StatusInternalServerError)
			return
		}
		status, body := h(form)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	client := ec2.New(ec2.Options{
		Region:       "us-east-1",
		BaseEndpoint: aws.String(srv.URL),
		Credentials:  credentials.NewStaticCredentialsProvider("AKIAEXAMPLEEXAMPLE01", "secretsecretsecretsecretsecretsecret0001", ""),
		Retryer:      aws.NopRetryer{},
	})
	return client, f
}

func (f *fakeEC2) actions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.requests))
	for i, r := range f.requests {
		out[i] = r["Action"]
	}
	return out
}

func xml(action, inner string) string {
	return fmt.Sprintf(`<%[1]sResponse xmlns="http://ec2.amazonaws.com/doc/2016-11-15/"><requestId>req-1</requestId>%[2]s</%[1]sResponse>`, action, inner)
}

const apiError = `<Response><Errors><Error><Code>UnauthorizedOperation</Code><Message>not allowed</Message></Error></Errors><RequestID>req-1</RequestID></Response>`

func TestDescribeTransitGatewayRouteTables(t *testing.T) {
	client, fake := newFakeEC2(t, map[string]func(map[string]string) (int, string){
		"DescribeTransitGatewayRouteTables": func(map[string]string) (int, string) {
			return 200, xml("DescribeTransitGatewayRouteTables", `<transitGatewayRouteTables>
				<item><transitGatewayRouteTableId>tgw-rtb-1</transitGatewayRouteTableId>
					<tagSet><item><key>Name</key><value>shared</value></item></tagSet></item>
				<item><transitGatewayRouteTableId>tgw-rtb-2</transitGatewayRouteTableId></item>
			</transitGatewayRouteTables>`)
		},
		"SearchTransitGatewayRoutes": func(form map[string]string) (int, string) {
			routes := `<item><destinationCidrBlock>10.1.0.0/16</destinationCidrBlock></item>`
			if form["TransitGatewayRouteTableId"] == "tgw-rtb-2" {
				routes = ``
			}
			return 200, xml("SearchTransitGatewayRoutes", `<routeSet>`+routes+`</routeSet><additionalRoutesAvailable>false</additionalRoutesAvailable>`)
		},
	})

	tables, err := DescribeTransitGatewayRouteTables(context.Background(), client)
	if err != nil {
		t.Fatalf("DescribeTransitGatewayRouteTables: %v", err)
	}
	if len(tables) != 2 {
		t.Fatalf("got %d tables, want 2", len(tables))
	}
	// Name tag when present, table id otherwise.
	if tables[0].Name != "shared" || tables[1].Name != "tgw-rtb-2" {
		t.Errorf("names = %q, %q", tables[0].Name, tables[1].Name)
	}
	if len(tables[0].Routes) != 1 || aws.ToString(tables[0].Routes[0].DestinationCidrBlock) != "10.1.0.0/16" {
		t.Errorf("routes of table 0 = %+v", tables[0].Routes)
	}
	if len(tables[1].Routes) != 0 {
		t.Errorf("routes of table 1 = %+v, want none", tables[1].Routes)
	}

	// Only active routes are requested, once per table.
	var searches []map[string]string
	fake.mu.Lock()
	for _, r := range fake.requests {
		if r["Action"] == "SearchTransitGatewayRoutes" {
			searches = append(searches, r)
		}
	}
	fake.mu.Unlock()
	if len(searches) != 2 {
		t.Fatalf("got %d route searches, want 2 (actions %v)", len(searches), fake.actions())
	}
	for _, s := range searches {
		if s["Filter.1.Name"] != "state" || s["Filter.1.Value.1"] != "active" {
			t.Errorf("route search filter = %v, want state=active", s)
		}
	}
}

func TestDescribeTransitGatewayRouteTablesListError(t *testing.T) {
	client, _ := newFakeEC2(t, map[string]func(map[string]string) (int, string){
		"DescribeTransitGatewayRouteTables": func(map[string]string) (int, string) { return 403, apiError },
	})

	tables, err := DescribeTransitGatewayRouteTables(context.Background(), client)
	if err == nil || !strings.Contains(err.Error(), "UnauthorizedOperation") {
		t.Fatalf("error = %v, want UnauthorizedOperation", err)
	}
	if tables != nil {
		t.Errorf("tables = %v, want nil", tables)
	}
}

// A failing SearchTransitGatewayRoutes is reported with the route table that
// failed.
func TestDescribeTransitGatewayRouteTablesSearchError(t *testing.T) {
	client, _ := newFakeEC2(t, map[string]func(map[string]string) (int, string){
		"DescribeTransitGatewayRouteTables": func(map[string]string) (int, string) {
			return 200, xml("DescribeTransitGatewayRouteTables", `<transitGatewayRouteTables><item><transitGatewayRouteTableId>tgw-rtb-1</transitGatewayRouteTableId></item></transitGatewayRouteTables>`)
		},
		"SearchTransitGatewayRoutes": func(map[string]string) (int, string) { return 403, apiError },
	})

	tables, err := DescribeTransitGatewayRouteTables(context.Background(), client)
	if err == nil {
		t.Fatal("expected the search error to be reported")
	}
	if !strings.Contains(err.Error(), "tgw-rtb-1") || !strings.Contains(err.Error(), "UnauthorizedOperation") {
		t.Errorf("error = %v, want it to name the route table and the cause", err)
	}
	if tables != nil {
		t.Errorf("tables = %v, want nil", tables)
	}
}

func TestGetTransitGatewayAttachmentsByAttachment(t *testing.T) {
	client, fake := newFakeEC2(t, map[string]func(map[string]string) (int, string){
		"DescribeTransitGatewayAttachments": func(map[string]string) (int, string) {
			return 200, xml("DescribeTransitGatewayAttachments", `<transitGatewayAttachments>
				<item><transitGatewayAttachmentId>tgw-attach-1</transitGatewayAttachmentId><resourceId>vpc-1</resourceId></item>
			</transitGatewayAttachments>`)
		},
	})

	got, err := GetTransitGatewayAttachmentsByAttachment(context.Background(), client, "tgw-attach-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || aws.ToString(got[0].ResourceId) != "vpc-1" {
		t.Errorf("attachments = %+v", got)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	req := fake.requests[0]
	if req["Filter.1.Name"] != "transit-gateway-attachment-id" || req["Filter.1.Value.1"] != "tgw-attach-1" {
		t.Errorf("filter = %v, want transit-gateway-attachment-id=tgw-attach-1", req)
	}
}

func TestGetTransitGatewayAttachmentsByAttachmentError(t *testing.T) {
	client, _ := newFakeEC2(t, map[string]func(map[string]string) (int, string){
		"DescribeTransitGatewayAttachments": func(map[string]string) (int, string) { return 403, apiError },
	})

	got, err := GetTransitGatewayAttachmentsByAttachment(context.Background(), client, "tgw-attach-1")
	if err == nil {
		t.Fatal("expected an error")
	}
	if len(got) != 0 {
		t.Errorf("attachments = %v, want none", got)
	}
}

func TestDescribeTransitGateway(t *testing.T) {
	client, fake := newFakeEC2(t, map[string]func(map[string]string) (int, string){
		"DescribeTransitGateways": func(map[string]string) (int, string) {
			return 200, xml("DescribeTransitGateways", `<transitGatewaySet>
				<item><transitGatewayId>tgw-0abc</transitGatewayId><tagSet><item><key>Name</key><value>main</value></item></tagSet></item>
			</transitGatewaySet>`)
		},
	})

	// The argument is the resource part of an ARN: "transit-gateway/<id>".
	tg, err := DescribeTransitGateway(context.Background(), client, aws.String("transit-gateway/tgw-0abc"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if aws.ToString(tg.TransitGatewayId) != "tgw-0abc" {
		t.Errorf("TransitGatewayId = %q", aws.ToString(tg.TransitGatewayId))
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	req := fake.requests[0]
	if req["Filter.1.Name"] != "transit-gateway-id" || req["Filter.1.Value.1"] != "tgw-0abc" {
		t.Errorf("filter = %v, want transit-gateway-id=tgw-0abc", req)
	}
}

func TestGetEC2ClientReusesCachedClient(t *testing.T) {
	cached := ec2.New(ec2.Options{Region: "us-east-1"})
	clients := map[string]map[string]*ec2.Client{
		"dev": {"us-east-1": cached},
	}

	region := "us-east-1"
	got, err := GetEC2Client(context.Background(), clients, "dev", &region)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != cached {
		t.Error("GetEC2Client built a new client instead of reusing the cached one")
	}
	if len(clients) != 1 || len(clients["dev"]) != 1 {
		t.Errorf("cache was modified: %v", clients)
	}
}
