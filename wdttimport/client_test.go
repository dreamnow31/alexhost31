package wdttimport

import (
 "context"
 "crypto/tls"
 "net"
 "net/http"
 "testing"
)

func TestIsPublicWDTTIP(t *testing.T) {
 cases:=[]struct{name,ip string;want bool}{
  {"public IPv4","8.8.8.8",true},
  {"public IPv6","2606:4700:4700::1111",true},
  {"loopback IPv4","127.0.0.1",false},
  {"private IPv4","10.0.0.1",false},
  {"private IPv4 range","192.168.1.1",false},
  {"link local IPv4","169.254.169.254",false},
  {"shared carrier range","100.64.0.1",false},
  {"documentation IPv4","203.0.113.10",false},
  {"deprecated relay IPv4","192.88.99.1",false},
  {"benchmark IPv4","198.18.0.1",false},
  {"loopback IPv6","::1",false},
  {"IPv4-mapped loopback IPv6","::ffff:127.0.0.1",false},
  {"unspecified IPv6","::",false},
  {"multicast IPv6","ff02::1",false},
  {"unique local IPv6","fd00::1",false},
  {"link local IPv6","fe80::1",false},
  {"documentation IPv6","2001:db8::1",false},
  {"IETF protocol assignment IPv6","2001:20::1",false},
  {"well-known NAT64 IPv6","64:ff9b::808:808",false},
  {"local-use NAT64 IPv6","64:ff9b:1::1",false},
  {"6to4 IPv6","2002::1",false},
  {"discard-only IPv6","100::1",false},
  {"documentation IPv6 range","3fff::1",false},
 }
 for _,tc:=range cases { t.Run(tc.name,func(t *testing.T){
  if got:=isPublicWDTTIP(net.ParseIP(tc.ip));got!=tc.want {t.Fatalf("isPublicWDTTIP(%s)=%v, want %v",tc.ip,got,tc.want)}
 }) }
}

func TestResolvePublicWDTTAddressesRejectsMixedPublicAndPrivateDNS(t *testing.T) {
 lookup:=func(context.Context,string)([]net.IPAddr,error) {
  return []net.IPAddr{{IP:net.ParseIP("8.8.8.8")},{IP:net.ParseIP("10.0.0.7")}},nil
 }
 if _,err:=resolvePublicWDTTAddresses(context.Background(),"panel.example",lookup);err==nil {
  t.Fatal("mixed public/private DNS answer must be rejected")
 }
}

func TestResolvePublicWDTTAddressesPinsOnlyValidatedIPs(t *testing.T) {
 lookup:=func(_ context.Context,host string)([]net.IPAddr,error) {
  if host!="panel.example" {t.Fatalf("unexpected lookup host %q",host)}
  return []net.IPAddr{{IP:net.ParseIP("8.8.8.8")},{IP:net.ParseIP("2606:4700:4700::1111")}},nil
 }
 got,err:=resolvePublicWDTTAddresses(context.Background(),"panel.example",lookup)
 if err!=nil {t.Fatal(err)}
 if len(got)!=2 || got[0].String()!="8.8.8.8" || got[1].String()!="2606:4700:4700::1111" {
  t.Fatalf("unexpected validated addresses: %v",got)
 }
}


type wdttRoundTripperFunc func(*http.Request) (*http.Response,error)
func (f wdttRoundTripperFunc) RoundTrip(req *http.Request) (*http.Response,error) { return f(req) }

func TestNewClientRejectsCustomRoundTripper(t *testing.T) {
 supplied:=&http.Client{Transport:wdttRoundTripperFunc(func(*http.Request)(*http.Response,error){return nil,nil})}
 if _,err:=NewClient("https://panel.example","admin","secret",supplied);err==nil {
  t.Fatal("custom RoundTripper must not bypass public-IP pinning")
 }
}

func TestNewClientRejectsInsecureSuppliedTLS(t *testing.T) {
 transport:=http.DefaultTransport.(*http.Transport).Clone()
 transport.TLSClientConfig=&tls.Config{InsecureSkipVerify:true}
 if _,err:=NewClient("https://panel.example","admin","secret",&http.Client{Transport:transport});err==nil {
  t.Fatal("insecure TLS configuration must be rejected")
 }
}

func TestNewClientHardensSuppliedHTTPTransport(t *testing.T) {
 transport:=http.DefaultTransport.(*http.Transport).Clone()
 transport.Proxy=http.ProxyFromEnvironment
 transport.DialContext=func(context.Context,string,string)(net.Conn,error){return nil,nil}
 transport.DialTLSContext=func(context.Context,string,string)(net.Conn,error){return nil,nil}
 client,err:=NewClient("https://panel.example","admin","secret",&http.Client{Transport:transport})
 if err!=nil { t.Fatal(err) }
 hardened,ok:=client.http.Transport.(*http.Transport)
 if !ok { t.Fatalf("unexpected transport type %T",client.http.Transport) }
 if hardened.Proxy!=nil { t.Fatal("supplied proxy must be disabled") }
 if hardened.DialContext==nil { t.Fatal("public-IP-pinning dialer was not installed") }
 if hardened.DialTLSContext!=nil || hardened.DialTLS!=nil { t.Fatal("alternate TLS dialers must be cleared") }
 if transport.Proxy==nil || transport.DialTLSContext==nil { t.Fatal("caller-owned transport must not be mutated") }
}


func TestNewClientUsesPinnedTransportByDefault(t *testing.T) {
 client,err:=NewClient("https://panel.example","admin","secret",nil)
 if err!=nil { t.Fatal(err) }
 transport,ok:=client.http.Transport.(*http.Transport)
 if !ok { t.Fatalf("unexpected transport type %T",client.http.Transport) }
 if transport.Proxy!=nil || transport.DialContext==nil {
  t.Fatal("default client must disable proxies and install the public-IP-pinning dialer")
 }
}


func TestNewClientRejectsMismatchedSuppliedTLSServerName(t *testing.T) {
 transport:=http.DefaultTransport.(*http.Transport).Clone()
 transport.TLSClientConfig=&tls.Config{ServerName:"other.example"}
 if _,err:=NewClient("https://panel.example","admin","secret",&http.Client{Transport:transport});err==nil {
  t.Fatal("mismatched TLS server name must be rejected")
 }
}
