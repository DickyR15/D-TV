package jsworker

import (
	"context"
	"net/netip"
	"testing"
)

func TestPublicDestinationPolicy(t *testing.T) {
	for _,host:=range []string{"localhost","127.0.0.1","10.0.0.1","[::1]","service.local","service.localhost","service.internal","router.home.arpa","service.onion","example.com:443","example.com."}{
		if validPublicHost(host){t.Fatalf("non-public host accepted: %s",host)}
		if _,err:=allowedURL("https://"+host+"/",host);err==nil{t.Fatal("invalid URL accepted")}
	}
	if _,err:=allowedURL("https://example.com/catalog","example.com");err!=nil{t.Fatal(err)}
	for _,raw:=range []string{"http://example.com/","https://user:password@example.com/","https://other.example/","https://example.com/#fragment"}{
		if _,err:=allowedURL(raw,"example.com");err==nil{t.Fatal("invalid destination accepted")}
	}
}

func TestPublicDialRejectsMixedDNSAnswers(t *testing.T) {
	public:=netip.MustParseAddr("8.8.8.8")
	for _,raw:=range []string{"127.0.0.1","10.0.0.1","172.16.0.1","192.168.0.1","169.254.169.254","100.64.0.1","::1","fc00::1","::ffff:192.168.0.1","fe80::1%eth0","2001:db8::1"}{
		ip:=netip.MustParseAddr(raw)
		for _,answers:=range [][]netip.Addr{{public,ip},{ip,public},{ip}}{
			if _,err:=publicDialIP(answers);err==nil{t.Fatal("mixed/non-public DNS answer accepted")}
		}
	}
	if _,err:=publicDialIP(nil);err==nil{t.Fatal("empty DNS answer accepted")}
	got,err:=publicDialIP([]netip.Addr{public,netip.MustParseAddr("1.1.1.1")})
	if err!=nil||got!=public{t.Fatal("public address selection failed")}
}

func TestPublicHeaderRejectsControlCharacters(t *testing.T){
	for _,value:=range []string{"bad\\u0001value","bad\\u007fvalue","bad\\r\\nvalue"}{
		raw:=`{"url":"https://example.com/","headers":{"Accept":"`+value+`"}}`
		_,cancel,err:=buildPublicFetch(context.Background(),"example.com",raw)
		cancel()
		if err==nil{t.Fatal("control character accepted")}
	}
}
