package common

import (
	"testing"
)

func TestCompareVersion(t *testing.T) {
	result, err := CompareVersion("v2.0.0", "v1.9.0")
	if err != nil {
		t.Fatal(err)
	}
	if result != 1 {
		t.Fatalf("wrong comparison, got %d", result)
	}
}

//func TestFetchLatestVersion(t *testing.T) {
//	result, err := FetchLatestVersion(context.Background())
//	if err != nil {
//		t.Fatal(err)
//	}
//	log.Println(result)
//}
