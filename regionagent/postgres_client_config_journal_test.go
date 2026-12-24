package regionagent

import (
 "encoding/json"
 "strings"
 "testing"
)

func TestOperationFingerprintsCanonicalizeMetadataAndUUIDCase(t *testing.T) {
 in:=validAgentOperation()
 in.Metadata=json.RawMessage(`{"reason":"user_requested","requested_by":"account"}`)
 requestOne,configOne,err:=operationFingerprints("prepare",in)
 if err!=nil{t.Fatal(err)}
 in.OperationID=strings.ToUpper(in.OperationID)
 in.ConfigurationID=strings.ToUpper(in.ConfigurationID)
 in.AccountID=strings.ToUpper(in.AccountID)
 in.DeviceID=strings.ToUpper(in.DeviceID)
 in.Metadata=json.RawMessage(`{ "requested_by" : "account", "reason" : "user_requested" }`)
 requestTwo,configTwo,err:=operationFingerprints("prepare",in)
 if err!=nil{t.Fatal(err)}
 if requestOne!=requestTwo||configOne!=configTwo{t.Fatal("canonical-equivalent request produced different fingerprints")}

 validateRequest,validateConfig,err:=operationFingerprints("validate",in)
 if err!=nil{t.Fatal(err)}
 if validateRequest==requestTwo{t.Fatal("different lifecycle operation must have a different request fingerprint")}
 if validateConfig!=configTwo{t.Fatal("lifecycle operation must not change immutable configuration fingerprint")}

 in.Metadata=json.RawMessage(`{"reason":"different"}`)
 _,changedConfig,err:=operationFingerprints("prepare",in)
 if err!=nil{t.Fatal(err)}
 if changedConfig==configTwo{t.Fatal("changed configuration metadata reused the same fingerprint")}
}
