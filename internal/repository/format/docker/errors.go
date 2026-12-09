package docker

import (
	"encoding/json"
	"net/http"
)

// Registry error codes.
const (
	CodeNameUnknown         = "NAME_UNKNOWN"
	CodeManifestUnknown     = "MANIFEST_UNKNOWN"
	CodeBlobUnknown         = "BLOB_UNKNOWN"
	CodeBlobUploadUnknown   = "BLOB_UPLOAD_UNKNOWN"
	CodeDigestInvalid       = "DIGEST_INVALID"
	CodeManifestInvalid     = "MANIFEST_INVALID"
	CodeManifestBlobUnknown = "MANIFEST_BLOB_UNKNOWN"
	CodeUnauthorized        = "UNAUTHORIZED"
	CodeDenied              = "DENIED"
	CodeUnsupported         = "UNSUPPORTED"
	CodeTooManyRequests     = "TOOMANYREQUESTS"
)

// WriteError writes a registry error body {"errors":[{code,message,detail}]}.
func WriteError(w http.ResponseWriter, status int, code, message string, detail any) {
	type registryError struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Detail  any    `json:"detail"`
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string][]registryError{"errors": {{code, message, detail}}})
}
