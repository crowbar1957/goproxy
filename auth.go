package main

import "encoding/base64"

func base64String(value string) string {
	return base64.StdEncoding.EncodeToString([]byte(value))
}
