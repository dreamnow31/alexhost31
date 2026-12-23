package regionagent

import (
 "testing"
 "strings"
)

func TestDerivedClientPassword(t *testing.T) {
 key:=[]byte(strings.Repeat("k",32))
 account:="123e4567-e89b-12d3-a456-426614174000"
 one:=deriveClientPassword(key,account)
 if len(one)!=16||one!=deriveClientPassword(key,account){t.Fatalf("derived password is not stable")}
 for _,r:=range one{if !strings.ContainsRune(passwordAlphabet,r){t.Fatalf("invalid character %q",r)}}
 if one==deriveClientPassword(key,"123e4567-e89b-12d3-a456-426614174001"){t.Fatal("different accounts share a password")}
}

func TestValidAccountRef(t *testing.T) {
 if !validAccountRef("123e4567-e89b-12d3-a456-426614174000"){t.Fatal("valid UUID rejected")}
 if validAccountRef("not-a-uuid"){t.Fatal("invalid UUID accepted")}
}
