package accountapi

import "testing"

func TestValidateTrafficPaygPolicy(t *testing.T) {
	tests := []struct {
		name string
		policy TrafficPaygPolicy
		wantErr bool
	}{
		{name:"disabled with zero price",policy:TrafficPaygPolicy{Enabled:false,PriceKopecksPerGB:0}},
		{name:"disabled with configured price",policy:TrafficPaygPolicy{Enabled:false,PriceKopecksPerGB:500}},
		{name:"enabled with positive price",policy:TrafficPaygPolicy{Enabled:true,PriceKopecksPerGB:500}},
		{name:"enabled with zero price",policy:TrafficPaygPolicy{Enabled:true,PriceKopecksPerGB:0},wantErr:true},
		{name:"negative price",policy:TrafficPaygPolicy{Enabled:false,PriceKopecksPerGB:-1},wantErr:true},
		{name:"price above safe maximum",policy:TrafficPaygPolicy{Enabled:false,PriceKopecksPerGB:maxTrafficPaygPriceKopecksPerGB+1},wantErr:true},
	}
	for _,tc:=range tests{
		t.Run(tc.name,func(t *testing.T){
			err:=validateTrafficPaygPolicy(tc.policy)
			if (err!=nil)!=tc.wantErr{t.Fatalf("validation error=%v, wantErr=%v",err,tc.wantErr)}
		})
	}
}
