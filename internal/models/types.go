package models

import "time"

// EnrollRequest contains parameters for starting an enrollment
type EnrollRequest struct {
	Username string `json:"username"`
	Finger   string `json:"finger"` // e.g., "right-index-finger"
}

// EnrollResponse contains the result of an enrollment operation
type EnrollResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Done    bool   `json:"done"`
	Stage   int    `json:"stage,omitempty"`
}

// VerifyRequest contains parameters for verification
type VerifyRequest struct {
	Username string `json:"username"`
}

// VerifyResponse contains the result of a verification
type VerifyResponse struct {
	Success  bool   `json:"success"`
	Verified bool   `json:"verified"`
	Message  string `json:"message"`
}

// IdentifyResponse contains the result of identification
type IdentifyResponse struct {
	Success  bool   `json:"success"`
	Username string `json:"username,omitempty"`
	Finger   string `json:"finger,omitempty"`
	Message  string `json:"message"`
}

// StatusResponse contains device status information
type StatusResponse struct {
	DeviceAvailable bool     `json:"device_available"`
	DevicePath      string   `json:"device_path,omitempty"`
	ScanType        string   `json:"scan_type,omitempty"`
	NumEnrollStages int      `json:"num_enroll_stages,omitempty"`
	InProgress      bool     `json:"in_progress"`
	CurrentOp       string   `json:"current_op,omitempty"`
	Users           []string `json:"enrolled_users,omitempty"`
}

// ErrorResponse is a standard error response
type ErrorResponse struct {
	Error string `json:"error"`
}

// EnrollProgress represents progress during enrollment
type EnrollProgress struct {
	Username  string    `json:"username"`
	Finger    string    `json:"finger"`
	Stage     int       `json:"stage"`
	Total     int       `json:"total"`
	Status    string    `json:"status"` // "enroll-stage-passed", "enroll-completed", etc.
	Done      bool      `json:"done"`
	Timestamp time.Time `json:"timestamp"`
}

// VerifyProgress represents progress during verification
type VerifyProgress struct {
	Username  string    `json:"username"`
	Status    string    `json:"status"` // "verify-match", "verify-no-match", etc.
	Verified  bool      `json:"verified"`
	Done      bool      `json:"done"`
	Timestamp time.Time `json:"timestamp"`
}

// OperationStatus tracks the current operation state
type OperationStatus struct {
	InProgress bool
	Type       string // "enroll", "verify", "identify"
	Username   string
	Finger     string
	StartTime  time.Time
}
