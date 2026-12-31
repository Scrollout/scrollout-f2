// Package settings has the values of the settings. A value exists only after its check passed.
package settings

// Fault says which rule a value breaks. Its text is the code in the settings API.
type Fault string

// All faults of a value.
const (
	FaultRequired          Fault = "required"
	FaultNotADomainName    Fault = "not-a-domain-name"
	FaultNotANextHop       Fault = "not-a-next-hop"
	FaultPortOutOfRange    Fault = "port-out-of-range"
	FaultIsTheGateway      Fault = "is-the-gateway"
	FaultNotAnOfferedLevel Fault = "not-an-offered-level"
)

func (f Fault) Error() string { return string(f) }
