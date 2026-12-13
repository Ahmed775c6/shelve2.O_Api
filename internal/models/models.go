package models

type AdminNoteInput struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

type JWTClaims struct {
	Subject    string `json:"sub"`
	Issuer     string `json:"iss"`
	Issued     int64  `json:"iat"`
	Expires    int64  `json:"exp"`
	RememberMe bool   `json:"rememberMe,omitempty"`
	Role       string `json:"role,omitempty"`
	AdminName  string `json:"adminName,omitempty"`
}
