package main

import "testing"

func TestRequireLoopback(t *testing.T) {
 for _,address:=range []string{"127.0.0.1:8787","[::1]:8787"}{if err:=requireLoopback(address);err!=nil{t.Errorf("%s rejected: %v",address,err)}}
 for _,address:=range []string{"0.0.0.0:8787","192.0.2.1:8787","localhost:8787","bad"}{if err:=requireLoopback(address);err==nil{t.Errorf("%s should be rejected",address)}}
}
