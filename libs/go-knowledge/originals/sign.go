// Signatures of requests: every S3-compatible store checks AWS Signature Version 4, an HMAC with
// SHA-256 over the request. It proves the right to use the bucket; confidentiality and the identity of
// both sides come from TLS and the sealing.

package originals

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

const (
	scheme        = "AWS4-HMAC-SHA256"
	signedHeaders = "host;x-amz-content-sha256;x-amz-date"
)

// signer signs with the access key of a bucket.
type signer struct {
	id, region string
	secret     []byte
}

// sign adds the signature to a request with this body. The path must not need any encoding.
func (s signer) sign(request *http.Request, body []byte, now time.Time) {
	moment := now.UTC().Format("20060102T150405Z")
	day, _, _ := strings.Cut(moment, "T")
	hash := hexHash(body)
	content := strings.Join([]string{
		request.Method, request.URL.Path, request.URL.RawQuery,
		"host:" + request.URL.Host, "x-amz-content-sha256:" + hash, "x-amz-date:" + moment, "",
		signedHeaders, hash,
	}, "\n")
	scope := strings.Join([]string{day, s.region, "s3", "aws4_request"}, "/")
	key := append([]byte("AWS4"), s.secret...)
	for part := range strings.SplitSeq(scope, "/") {
		key = mac(key, part)
	}
	signature := mac(key, strings.Join([]string{scheme, moment, scope, hexHash([]byte(content))}, "\n"))
	request.Header.Set("X-Amz-Date", moment)
	request.Header.Set("X-Amz-Content-Sha256", hash)
	request.Header.Set("Authorization", scheme+" Credential="+s.id+"/"+scope+
		", SignedHeaders="+signedHeaders+", Signature="+hex.EncodeToString(signature))
}

// mac returns the HMAC of a text.
func mac(key []byte, text string) []byte {
	made := hmac.New(sha256.New, key)
	made.Write([]byte(text))
	return made.Sum(nil)
}

// hexHash returns the SHA-256 of data in hexadecimal form.
func hexHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
