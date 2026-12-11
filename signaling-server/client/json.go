package client

import "encoding/json"

func marshal(value any) []byte {
	data, err := json.Marshal(value)
	if err != nil { return []byte("{}") }
	return data
}
