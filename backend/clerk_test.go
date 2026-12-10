package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
)

func TestParseRSAPublicKey(t *testing.T) {
	// Sample small valid modulus and exponent
	nBase64 := "u1W1x6q_z-pL9iLz"
	eBase64 := "AQAB" // 65537

	pubKey, err := parseRSAPublicKey(nBase64, eBase64)
	if err != nil {
		t.Fatalf("Failed to parse RSA public key: %v", err)
	}
	if pubKey.E != 65537 {
		t.Errorf("Expected exponent 65537, got %d", pubKey.E)
	}
	if pubKey.N.BitLen() == 0 {
		t.Errorf("Expected non-zero modulus bit length")
	}
}

func TestClerkSyncHandlerMissingToken(t *testing.T) {
	setupTestDB(t)

	app := fiber.New()
	app.Post("/auth/clerk/sync", clerkSyncHandler)
	app.Post("/t/:tenant/auth/clerk/sync", clerkSyncHandler)

	// 1. Missing token
	req := httptest.NewRequest("POST", "/auth/clerk/sync", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "application/json")

	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("App test failed: %v", err)
	}

	if resp.StatusCode != fiber.StatusBadRequest {
		t.Errorf("Expected 400 Bad Request for missing token, got %d", resp.StatusCode)
	}

	// 2. Tenant-scoped route with invalid token
	reqTenant := httptest.NewRequest("POST", "/t/default/auth/clerk/sync", bytes.NewReader([]byte(`{"token": "invalid.jwt.token"}`)))
	reqTenant.Header.Set("Content-Type", "application/json")

	respTenant, err := app.Test(reqTenant)
	if err != nil {
		t.Fatalf("Tenant test failed: %v", err)
	}

	if respTenant.StatusCode != fiber.StatusUnauthorized {
		t.Errorf("Expected 401 Unauthorized for invalid clerk token, got %d", respTenant.StatusCode)
	}
}

func TestCreateUniqueTenantSlug(t *testing.T) {
	setupTestDB(t)

	// 1. Normal name
	slug1 := createUniqueTenantSlug("Dr. Smith Clinic")
	if slug1 != "dr-smith-clinic" {
		t.Errorf("Expected 'dr-smith-clinic', got '%s'", slug1)
	}

	// 2. Reserved slug (e.g. "admin")
	slugReserved := createUniqueTenantSlug("Admin")
	if slugReserved == "admin" || slugReserved != "admin-1" {
		t.Errorf("Expected 'admin-1' for reserved slug, got '%s'", slugReserved)
	}

	// 3. Duplicate handling
	t1 := Tenant{Name: "Alpha Dental", Slug: "alpha-dental"}
	if err := db.Create(&t1).Error; err != nil {
		t.Fatalf("Failed to create tenant: %v", err)
	}

	slugDup := createUniqueTenantSlug("Alpha Dental")
	if slugDup != "alpha-dental-1" {
		t.Errorf("Expected 'alpha-dental-1' for duplicate, got '%s'", slugDup)
	}
}

func TestFetchClerkUserProfile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk_test_secret123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/v1/users/user_abc123" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"first_name": "Jane",
			"last_name": "Wanjiku",
			"primary_email_address_id": "idn_2",
			"email_addresses": [
				{"id": "idn_1", "email_address": "old@example.com", "verification": {"status": "verified"}},
				{"id": "idn_2", "email_address": "jane.wanjiku@gmail.com", "verification": {"status": "verified"}}
			]
		}`))
	}))
	defer srv.Close()

	prevBase := clerkAPIBaseURL
	clerkAPIBaseURL = srv.URL
	defer func() { clerkAPIBaseURL = prevBase }()

	email, fullName, err := fetchClerkUserProfile("user_abc123", "sk_test_secret123")
	if err != nil {
		t.Fatalf("Expected no error fetching profile, got %v", err)
	}
	if email != "jane.wanjiku@gmail.com" {
		t.Errorf("Expected primary email 'jane.wanjiku@gmail.com', got '%s'", email)
	}
	if fullName != "Jane Wanjiku" {
		t.Errorf("Expected full name 'Jane Wanjiku', got '%s'", fullName)
	}
}

func TestFetchClerkUserProfileRejectsUnverifiedPrimaryEmail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"first_name": "Jane",
			"last_name": "Wanjiku",
			"primary_email_address_id": "idn_2",
			"email_addresses": [
				{"id": "idn_2", "email_address": "jane.wanjiku@gmail.com", "verification": {"status": "unverified"}}
			]
		}`))
	}))
	defer srv.Close()

	prevBase := clerkAPIBaseURL
	clerkAPIBaseURL = srv.URL
	defer func() { clerkAPIBaseURL = prevBase }()

	_, _, err := fetchClerkUserProfile("user_unverified", "sk_test_secret123")
	if !errors.Is(err, errClerkUnverifiedEmail) {
		t.Fatalf("Expected errClerkUnverifiedEmail, got %v", err)
	}
}

func TestSignupAndClerkAutoProvisionPermissions(t *testing.T) {
	setupTestDB(t)
	_ = os.Setenv("JWT_SECRET", "test-jwt-secret-key-at-least-32-chars!!")
	defer os.Unsetenv("JWT_SECRET")

	// Generate ephemeral RSA keypair for mock Clerk JWKS
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("Failed to generate RSA key: %v", err)
	}
	nEnc := base64.RawURLEncoding.EncodeToString(privKey.N.Bytes())
	eEnc := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(privKey.E)).Bytes())

	jwksSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ClerkJWKS{
			Keys: []ClerkJSONWebKey{{
				Kty: "RSA",
				Use: "sig",
				Kid: "test-kid-perm",
				N:   nEnc,
				E:   eEnc,
			}},
		})
	}))
	defer jwksSrv.Close()

	prevJWKS := os.Getenv("CLERK_JWKS_URL")
	prevIssuer := os.Getenv("CLERK_ISSUER")
	_ = os.Setenv("CLERK_JWKS_URL", jwksSrv.URL)
	_ = os.Setenv("CLERK_ISSUER", "https://clerk.booka.test")
	defer func() {
		if prevJWKS == "" {
			_ = os.Unsetenv("CLERK_JWKS_URL")
		} else {
			_ = os.Setenv("CLERK_JWKS_URL", prevJWKS)
		}
		if prevIssuer == "" {
			_ = os.Unsetenv("CLERK_ISSUER")
		} else {
			_ = os.Setenv("CLERK_ISSUER", prevIssuer)
		}
	}()

	signClerkJWT := func(sub, email, name string) string {
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"sub":   sub,
			"email": email,
			"name":  name,
			"iss":   "https://clerk.booka.test",
			"azp":   "http://localhost:3000",
			"nbf":   time.Now().Add(-5 * time.Second).Unix(),
			"exp":   time.Now().Add(time.Hour).Unix(),
		})
		tok.Header["kid"] = "test-kid-perm"
		signed, signErr := tok.SignedString(privKey)
		if signErr != nil {
			t.Fatalf("Failed to sign mock Clerk JWT: %v", signErr)
		}
		return signed
	}

	app := fiber.New()
	app.Post("/auth/register", companyRegisterHandler)
	app.Post("/auth/clerk/sync", clerkSyncHandler)
	app.Post("/t/:tenant/auth/clerk/sync", clerkSyncHandler)
	app.Get("/t/:tenant/me", jwtMiddleware, tenantUserMiddleware, getTenantMeHandler)

	// 1. Standard company signup assigns RoleTenantAdmin and all 9 permissions
	regBody := []byte(`{"company_name":"Nairobi Heart Care","admin_email":"founder@nairobiheart.test","admin_password":"SecurePassword123!"}`)
	regReq := httptest.NewRequest("POST", "/auth/register", bytes.NewReader(regBody))
	regReq.Header.Set("Content-Type", "application/json")
	regResp, err := app.Test(regReq, 10000)
	if err != nil || regResp.StatusCode != http.StatusCreated {
		t.Fatalf("Expected 201 on /auth/register, got status=%d err=%v", regResp.StatusCode, err)
	}
	var regData struct {
		TenantID    string   `json:"tenant_id"`
		Role        string   `json:"role"`
		Permissions []string `json:"permissions"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&regData)
	if regData.Role != RoleTenantAdmin || len(regData.Permissions) != len(AllPermissions) {
		t.Fatalf("Expected role=tenant_admin and %d permissions on /auth/register, got role=%s perms=%v",
			len(AllPermissions), regData.Role, regData.Permissions)
	}
	var regUser User
	db.Where("email = ?", "founder@nairobiheart.test").First(&regUser)
	regDBPerms, _ := getUserPermissions(regUser.ID)
	if len(regDBPerms) != len(AllPermissions) {
		t.Fatalf("Expected %d DB UserPermission rows for registered admin, got %d", len(AllPermissions), len(regDBPerms))
	}

	// 2. Global Google/Clerk signup auto-creates clinic and assigns RoleTenantAdmin + all 9 permissions
	clerkJWT := signClerkJWT("user_clerk_owner_1", "owner.google@westlandsclinic.test", "Dr. Ochieng")
	syncBody, _ := json.Marshal(map[string]string{
		"token":        clerkJWT,
		"company_name": "Westlands Care Clinic",
	})
	syncReq := httptest.NewRequest("POST", "/auth/clerk/sync", bytes.NewReader(syncBody))
	syncReq.Header.Set("Content-Type", "application/json")
	syncResp, err := app.Test(syncReq, 10000)
	if err != nil || syncResp.StatusCode != http.StatusOK {
		t.Fatalf("Expected 200 on global /auth/clerk/sync, got status=%d err=%v", syncResp.StatusCode, err)
	}
	var syncData struct {
		Token string `json:"token"`
		User  struct {
			ID          uint     `json:"id"`
			Role        string   `json:"role"`
			Permissions []string `json:"permissions"`
		} `json:"user"`
		Tenant struct {
			Slug string `json:"slug"`
		} `json:"tenant"`
	}
	_ = json.NewDecoder(syncResp.Body).Decode(&syncData)
	if syncData.User.Role != RoleTenantAdmin || len(syncData.User.Permissions) != len(AllPermissions) {
		t.Fatalf("Expected tenant_admin + %d permissions on Google signup, got role=%s perms=%v",
			len(AllPermissions), syncData.User.Role, syncData.User.Permissions)
	}
	clerkDBPerms, _ := getUserPermissions(syncData.User.ID)
	if len(clerkDBPerms) != len(AllPermissions) {
		t.Fatalf("Expected %d DB UserPermission rows for Google signup owner, got %d", len(AllPermissions), len(clerkDBPerms))
	}

	// Verify /t/:tenant/me returns all 9 permissions using issued Booka JWT
	meReq := httptest.NewRequest("GET", "/t/"+syncData.Tenant.Slug+"/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+syncData.Token)
	meResp, err := app.Test(meReq, 10000)
	if err != nil || meResp.StatusCode != http.StatusOK {
		t.Fatalf("Expected 200 on /t/%s/me, got status=%d err=%v", syncData.Tenant.Slug, meResp.StatusCode, err)
	}
	var meData struct {
		Role        string   `json:"role"`
		Permissions []string `json:"permissions"`
	}
	_ = json.NewDecoder(meResp.Body).Decode(&meData)
	if meData.Role != RoleTenantAdmin || len(meData.Permissions) != len(AllPermissions) {
		t.Fatalf("Expected /me role=tenant_admin and %d permissions, got role=%s perms=%v",
			len(AllPermissions), meData.Role, meData.Permissions)
	}

	// 3. Tenant-scoped Clerk auto-provisioning creates RoleStaff with viewer permissions (not empty)
	staffJWT := signClerkJWT("user_clerk_staff_1", "frontdesk@westlandsclinic.test", "Grace Frontdesk")
	staffSyncBody, _ := json.Marshal(map[string]string{"token": staffJWT})
	staffReq := httptest.NewRequest("POST", "/t/"+syncData.Tenant.Slug+"/auth/clerk/sync", bytes.NewReader(staffSyncBody))
	staffReq.Header.Set("Content-Type", "application/json")
	staffResp, err := app.Test(staffReq, 10000)
	if err != nil || staffResp.StatusCode != http.StatusOK {
		t.Fatalf("Expected 200 on tenant /auth/clerk/sync, got status=%d err=%v", staffResp.StatusCode, err)
	}
	var staffSyncData struct {
		User struct {
			ID          uint     `json:"id"`
			Role        string   `json:"role"`
			Permissions []string `json:"permissions"`
		} `json:"user"`
	}
	_ = json.NewDecoder(staffResp.Body).Decode(&staffSyncData)
	if staffSyncData.User.Role != RoleStaff {
		t.Fatalf("Expected tenant auto-provisioned user role=staff, got %s", staffSyncData.User.Role)
	}
	joined := strings.Join(staffSyncData.User.Permissions, ",")
	if len(staffSyncData.User.Permissions) != len(PermissionPresets["viewer"]) ||
		!strings.Contains(joined, PermAppointmentsView) || !strings.Contains(joined, PermDoctorsView) {
		t.Fatalf("Expected viewer permissions [appointments.view, doctors.view] for auto-provisioned staff, got %v",
			staffSyncData.User.Permissions)
	}

	// 4. Existing registered email (case-insensitive) signing in with Google MUST NOT auto-link without password or invite token
	existingBody := []byte(`{"company_name":"Mombasa Dental","admin_email":"MixedCase.Owner@MombasaDental.test","admin_password":"SecurePassword123!"}`)
	existingRegReq := httptest.NewRequest("POST", "/auth/register", bytes.NewReader(existingBody))
	existingRegReq.Header.Set("Content-Type", "application/json")
	if _, err := app.Test(existingRegReq, 10000); err != nil {
		t.Fatalf("Failed to pre-register existing company: %v", err)
	}

	var tenantCountBefore int64
	db.Model(&Tenant{}).Count(&tenantCountBefore)

	existingGoogleJWT := signClerkJWT("user_clerk_existing_1", "mixedcase.owner@mombasadental.test", "Mombasa Owner")
	existingSyncBody, _ := json.Marshal(map[string]string{
		"token":        existingGoogleJWT,
		"company_name": "Should Not Create Second Clinic",
	})
	existingSyncReq := httptest.NewRequest("POST", "/auth/clerk/sync", bytes.NewReader(existingSyncBody))
	existingSyncReq.Header.Set("Content-Type", "application/json")
	existingSyncResp, err := app.Test(existingSyncReq, 10000)
	if err != nil || existingSyncResp.StatusCode != http.StatusOK {
		t.Fatalf("Expected 200 link_required response when email matches password account, got status=%d err=%v", existingSyncResp.StatusCode, err)
	}
	var unlinkedResp struct {
		LinkRequired     bool   `json:"link_required"`
		RequiresPassword bool   `json:"requires_password"`
		Token            string `json:"token"`
	}
	_ = json.NewDecoder(existingSyncResp.Body).Decode(&unlinkedResp)
	if !unlinkedResp.LinkRequired || !unlinkedResp.RequiresPassword || unlinkedResp.Token != "" {
		t.Fatalf("Expected link_required without session token for email-only Clerk sync, got %+v", unlinkedResp)
	}

	var mombasaUserBefore User
	db.Where("LOWER(email) = ?", "mixedcase.owner@mombasadental.test").First(&mombasaUserBefore)
	if mombasaUserBefore.ClerkUserID != "" {
		t.Fatalf("Expected clerk_user_id to stay unlinked without password/invite confirmation, got %q", mombasaUserBefore.ClerkUserID)
	}

	// Confirming with the existing password links the Clerk identity, bumps token_version, and records audit log
	existingLinkBody, _ := json.Marshal(map[string]any{
		"token":         existingGoogleJWT,
		"confirm_link":  true,
		"link_password": "SecurePassword123!",
	})
	existingLinkReq := httptest.NewRequest("POST", "/auth/clerk/sync", bytes.NewReader(existingLinkBody))
	existingLinkReq.Header.Set("Content-Type", "application/json")
	existingLinkResp, err := app.Test(existingLinkReq, 10000)
	if err != nil || existingLinkResp.StatusCode != http.StatusOK {
		t.Fatalf("Expected 200 after password confirmation link, got status=%d err=%v", existingLinkResp.StatusCode, err)
	}

	var existingSyncData struct {
		IsNewAccount bool `json:"is_new_account"`
		User         struct {
			ID          uint     `json:"id"`
			Role        string   `json:"role"`
			ClerkUserID string   `json:"clerk_user_id"`
			Permissions []string `json:"permissions"`
		} `json:"user"`
		Tenant struct {
			Slug string `json:"slug"`
		} `json:"tenant"`
	}
	_ = json.NewDecoder(existingLinkResp.Body).Decode(&existingSyncData)
	if existingSyncData.IsNewAccount {
		t.Fatalf("Expected is_new_account=false for already-registered email")
	}
	if existingSyncData.Tenant.Slug != "mombasa-dental" || existingSyncData.User.ClerkUserID != "user_clerk_existing_1" {
		t.Fatalf("Expected existing tenant 'mombasa-dental' linked to Clerk ID, got tenant=%s clerkID=%s",
			existingSyncData.Tenant.Slug, existingSyncData.User.ClerkUserID)
	}
	if existingSyncData.User.Role != RoleTenantAdmin || len(existingSyncData.User.Permissions) != len(AllPermissions) {
		t.Fatalf("Expected existing tenant_admin to keep all %d permissions, got role=%s perms=%v",
			len(AllPermissions), existingSyncData.User.Role, existingSyncData.User.Permissions)
	}
	var mombasaUserAfter User
	db.First(&mombasaUserAfter, existingSyncData.User.ID)
	if mombasaUserAfter.TokenVersion != mombasaUserBefore.TokenVersion+1 {
		t.Fatalf("Expected token_version bumped on Clerk link (before=%d after=%d)", mombasaUserBefore.TokenVersion, mombasaUserAfter.TokenVersion)
	}
	var linkAuditCount int64
	db.Model(&AuditLog{}).Where("action = ? AND actor_user_id = ?", "link_clerk", mombasaUserAfter.ID).Count(&linkAuditCount)
	if linkAuditCount == 0 {
		t.Fatalf("Expected link_clerk audit log entry for user %d", mombasaUserAfter.ID)
	}

	var tenantCountAfter int64
	db.Model(&Tenant{}).Count(&tenantCountAfter)
	if tenantCountAfter != tenantCountBefore {
		t.Fatalf("Expected no duplicate tenant created for already-registered email (before=%d after=%d)", tenantCountBefore, tenantCountAfter)
	}

	// 5. Account link flow rejects empty/wrong password even with confirm_link=true, and succeeds only with valid password
	nakuruBody := []byte(`{"company_name":"Nakuru Care","admin_email":"nakuru@clinic.test","admin_password":"NakuruPassword123!"}`)
	nakuruRegReq := httptest.NewRequest("POST", "/auth/register", bytes.NewReader(nakuruBody))
	nakuruRegReq.Header.Set("Content-Type", "application/json")
	if _, err := app.Test(nakuruRegReq, 10000); err != nil {
		t.Fatalf("Failed to pre-register Nakuru clinic: %v", err)
	}

	nakuruJWT := signClerkJWT("user_clerk_nakuru_1", "nakuru@clinic.test", "Dr. Nakuru")
	confirmNoPwdBody, _ := json.Marshal(map[string]interface{}{
		"token":        nakuruJWT,
		"confirm_link": true,
	})
	confirmNoPwdReq := httptest.NewRequest("POST", "/auth/clerk/sync", bytes.NewReader(confirmNoPwdBody))
	confirmNoPwdReq.Header.Set("Content-Type", "application/json")
	confirmNoPwdResp, err := app.Test(confirmNoPwdReq, 10000)
	if err != nil || confirmNoPwdResp.StatusCode != http.StatusOK {
		t.Fatalf("Expected 200 link_required when confirm_link lacks password/invite, got status=%d err=%v", confirmNoPwdResp.StatusCode, err)
	}
	var linkResp struct {
		LinkRequired bool   `json:"link_required"`
		Token        string `json:"token"`
	}
	_ = json.NewDecoder(confirmNoPwdResp.Body).Decode(&linkResp)
	if !linkResp.LinkRequired || linkResp.Token != "" {
		t.Fatalf("Expected link_required without token when password/invite missing, got %+v", linkResp)
	}

	// Wrong password must fail with 401
	wrongPwdBody, _ := json.Marshal(map[string]interface{}{
		"token":         nakuruJWT,
		"confirm_link":  true,
		"link_password": "WrongPassword123!",
	})
	wrongPwdReq := httptest.NewRequest("POST", "/auth/clerk/sync", bytes.NewReader(wrongPwdBody))
	wrongPwdReq.Header.Set("Content-Type", "application/json")
	wrongPwdResp, _ := app.Test(wrongPwdReq, 10000)
	if wrongPwdResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Expected 401 for wrong link password, got %d", wrongPwdResp.StatusCode)
	}

	var preLinkUser User
	db.Where("LOWER(email) = ?", "nakuru@clinic.test").First(&preLinkUser)
	if preLinkUser.ClerkUserID != "" {
		t.Fatalf("Expected clerk_user_id to stay empty after wrong password, got %q", preLinkUser.ClerkUserID)
	}

	confirmSyncBody, _ := json.Marshal(map[string]interface{}{
		"token":         nakuruJWT,
		"confirm_link":  true,
		"link_password": "NakuruPassword123!",
	})
	confirmReq := httptest.NewRequest("POST", "/auth/clerk/sync", bytes.NewReader(confirmSyncBody))
	confirmReq.Header.Set("Content-Type", "application/json")
	confirmResp, err := app.Test(confirmReq, 10000)
	if err != nil || confirmResp.StatusCode != http.StatusOK {
		t.Fatalf("Expected 200 on password-confirmed link, got status=%d err=%v", confirmResp.StatusCode, err)
	}
	var confirmed struct {
		Token string `json:"token"`
		User  struct {
			ClerkUserID string `json:"clerk_user_id"`
		} `json:"user"`
	}
	_ = json.NewDecoder(confirmResp.Body).Decode(&confirmed)
	if confirmed.Token == "" || confirmed.User.ClerkUserID != "user_clerk_nakuru_1" {
		t.Fatalf("Expected Booka JWT and linked clerk_user_id after confirmed link, got %+v", confirmed)
	}
}

func TestClerkSecurityHardening(t *testing.T) {
	setupTestDB(t)
	_ = os.Setenv("JWT_SECRET", "test-jwt-secret-key-at-least-32-chars!!")
	defer os.Unsetenv("JWT_SECRET")

	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("Failed to generate RSA key: %v", err)
	}
	nEnc := base64.RawURLEncoding.EncodeToString(privKey.N.Bytes())
	eEnc := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(privKey.E)).Bytes())

	jwksShouldFail := false
	jwksSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if jwksShouldFail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ClerkJWKS{
			Keys: []ClerkJSONWebKey{{Kty: "RSA", Use: "sig", Kid: "hardening-kid", N: nEnc, E: eEnc}},
		})
	}))
	defer jwksSrv.Close()

	emailVerifiedStatus := "verified"
	clerkAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/users/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		sub := strings.TrimPrefix(r.URL.Path, "/v1/users/")
		email := "verified@hardeningclinic.test"
		if sub == "user_unverified_sub" {
			email = "unverified@hardeningclinic.test"
		} else if sub == "user_pa_sub" {
			email = "boss@platform.internal"
		} else if sub == "user_invite_sub" {
			email = "invited.doc@hardeningclinic.test"
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{
			"first_name": "Test",
			"last_name": "User",
			"primary_email_address_id": "idn_p",
			"email_addresses": [
				{"id": "idn_p", "email_address": %q, "verification": {"status": %q}}
			]
		}`, email, emailVerifiedStatus)
	}))
	defer clerkAPISrv.Close()

	prevBase := clerkAPIBaseURL
	clerkAPIBaseURL = clerkAPISrv.URL
	defer func() { clerkAPIBaseURL = prevBase }()

	t.Setenv("CLERK_JWKS_URL", jwksSrv.URL)
	t.Setenv("CLERK_ISSUER", "https://clerk.hardening.test")
	t.Setenv("CLERK_ALLOWED_ORIGINS", "https://app.booka.co.ke,http://localhost:3000")
	t.Setenv("CLERK_SECRET_KEY", "sk_test_mock_secret")

	clearJWKSCache := func() {
		clerkJWKSCacheMu.Lock()
		clerkJWKSCache = map[string]*rsa.PublicKey{}
		clerkJWKSCacheExp = time.Time{}
		clerkJWKSCacheMu.Unlock()
	}
	clearJWKSCache()

	signClaims := func(claims jwt.MapClaims) string {
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		tok.Header["kid"] = "hardening-kid"
		s, err := tok.SignedString(privKey)
		if err != nil {
			t.Fatalf("failed signing jwt: %v", err)
		}
		return s
	}

	app := fiber.New()
	limiter := newClerkSyncRateLimiter()
	app.Post("/auth/clerk/sync", limiter, clerkSyncHandler)
	app.Post("/t/:tenant/auth/clerk/sync", limiter, clerkSyncHandler)

	var clinic Tenant
	db.Where("slug = ?", "default").First(&clinic)
	if clinic.ID == 0 {
		clinic = Tenant{Name: "Hardening Clinic", Slug: "default", BookingLinkEnabled: true, AllowedEmbedOrigins: "[]"}
		db.Create(&clinic)
	}
	paPass, _ := hashPassword("PlatformAdminPass123!")
	pa := User{Email: "boss@platform.internal", Password: paPass, Role: RolePlatformAdmin, Status: "active", TokenVersion: 1}
	db.Create(&pa)

	clinicAdmin := User{Email: "clinicadmin@hardening.test", Role: RoleTenantAdmin, TenantID: clinic.ID, Status: "active", TokenVersion: 1}
	db.Create(&clinicAdmin)
	adminTok, _ := createTenantJWTToken(clinicAdmin.ID, clinicAdmin.Email, clinic.ID, RoleTenantAdmin, clinicAdmin.TokenVersion)
	app.Post("/t/:tenant/admin/users", jwtMiddleware, tenantUserMiddleware, tenantAdminMiddleware, createTenantUserHandler)

	syncPost := func(path string, body map[string]any) *http.Response {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req, 10000)
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		return resp
	}

	// 1. Platform admin rejected with 403 + audit log
	paTok := signClaims(jwt.MapClaims{
		"sub": "user_pa_sub",
		"iss": "https://clerk.hardening.test",
		"azp": "http://localhost:3000",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	respPA := syncPost("/auth/clerk/sync", map[string]any{"token": paTok})
	if respPA.StatusCode != http.StatusForbidden {
		t.Fatalf("Expected 403 rejecting platform_admin Clerk login, got %d", respPA.StatusCode)
	}
	var paAudits int64
	db.Model(&AuditLog{}).Where("action = ?", "clerk_login_rejected_platform_admin").Count(&paAudits)
	if paAudits == 0 {
		t.Fatalf("Expected audit entry for rejected platform_admin Clerk login")
	}

	// 2. Unverified primary email in Clerk API rejected with 403
	emailVerifiedStatus = "unverified"
	unverifiedTok := signClaims(jwt.MapClaims{
		"sub": "user_unverified_sub",
		"iss": "https://clerk.hardening.test",
		"azp": "http://localhost:3000",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	respUnv := syncPost("/t/default/auth/clerk/sync", map[string]any{"token": unverifiedTok})
	if respUnv.StatusCode != http.StatusForbidden {
		t.Fatalf("Expected 403 rejecting unverified primary email, got %d", respUnv.StatusCode)
	}
	emailVerifiedStatus = "verified"

	// 3. Wrong issuer rejected with 401
	wrongIssTok := signClaims(jwt.MapClaims{
		"sub": "user_verified_sub",
		"iss": "https://evil-clerk.example.com",
		"azp": "http://localhost:3000",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	if got := syncPost("/t/default/auth/clerk/sync", map[string]any{"token": wrongIssTok}).StatusCode; got != http.StatusUnauthorized {
		t.Fatalf("Expected 401 for wrong issuer, got %d", got)
	}

	// 4. Unauthorized azp rejected with 401
	badAZPTok := signClaims(jwt.MapClaims{
		"sub": "user_verified_sub",
		"iss": "https://clerk.hardening.test",
		"azp": "https://evil.attacker.com",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	if got := syncPost("/t/default/auth/clerk/sync", map[string]any{"token": badAZPTok}).StatusCode; got != http.StatusUnauthorized {
		t.Fatalf("Expected 401 for unauthorized azp, got %d", got)
	}

	// 5. Expired beyond 30s leeway rejected (401); within 30s leeway allowed (200)
	expiredTok := signClaims(jwt.MapClaims{
		"sub": "user_verified_sub",
		"iss": "https://clerk.hardening.test",
		"azp": "http://localhost:3000",
		"exp": time.Now().Add(-45 * time.Second).Unix(),
	})
	if got := syncPost("/t/default/auth/clerk/sync", map[string]any{"token": expiredTok}).StatusCode; got != http.StatusUnauthorized {
		t.Fatalf("Expected 401 for expired token beyond 30s leeway, got %d", got)
	}

	futureNBFTok := signClaims(jwt.MapClaims{
		"sub": "user_verified_sub",
		"iss": "https://clerk.hardening.test",
		"azp": "http://localhost:3000",
		"nbf": time.Now().Add(45 * time.Second).Unix(),
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	if got := syncPost("/t/default/auth/clerk/sync", map[string]any{"token": futureNBFTok}).StatusCode; got != http.StatusUnauthorized {
		t.Fatalf("Expected 401 for nbf beyond 30s leeway, got %d", got)
	}

	leewayOKTok := signClaims(jwt.MapClaims{
		"sub": "user_verified_sub",
		"iss": "https://clerk.hardening.test",
		"azp": "https://app.booka.co.ke",
		"nbf": time.Now().Add(15 * time.Second).Unix(),
		"exp": time.Now().Add(-15 * time.Second).Unix(),
	})
	if got := syncPost("/t/default/auth/clerk/sync", map[string]any{"token": leewayOKTok}).StatusCode; got != http.StatusOK {
		t.Fatalf("Expected 200 within 30s exp/nbf leeway, got %d", got)
	}

	// 6. Fail closed if JWKS cannot be fetched (cache empty)
	clearJWKSCache()
	jwksShouldFail = true
	failJWKSResp := syncPost("/t/default/auth/clerk/sync", map[string]any{"token": signClaims(jwt.MapClaims{
		"sub": "user_verified_sub",
		"iss": "https://clerk.hardening.test",
		"azp": "http://localhost:3000",
		"exp": time.Now().Add(time.Hour).Unix(),
	})})
	if failJWKSResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Expected 401 fail-closed when JWKS unreachable, got %d", failJWKSResp.StatusCode)
	}
	jwksShouldFail = false

	// 7. Tenant-admin invite token links staff user cleanly, bumps token_version, clears token & writes audit log
	invPayload, _ := json.Marshal(map[string]any{
		"email":  "invited.doc@hardeningclinic.test",
		"preset": "clinician",
	})
	invReq := httptest.NewRequest("POST", "/t/default/admin/users", bytes.NewReader(invPayload))
	invReq.Header.Set("Content-Type", "application/json")
	invReq.Header.Set("Authorization", "Bearer "+adminTok)
	invResp, _ := app.Test(invReq, 10000)
	if invResp.StatusCode != http.StatusCreated {
		t.Fatalf("Expected 201 creating invited user, got %d", invResp.StatusCode)
	}
	var invCreated struct {
		ID          uint   `json:"id"`
		InviteToken string `json:"invite_token"`
	}
	_ = json.NewDecoder(invResp.Body).Decode(&invCreated)
	if invCreated.InviteToken == "" {
		t.Fatalf("Expected invite_token returned on staff creation")
	}

	inviteTok := signClaims(jwt.MapClaims{
		"sub": "user_invite_sub",
		"iss": "https://clerk.hardening.test",
		"azp": "http://localhost:3000",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	respInvLink := syncPost("/t/default/auth/clerk/sync", map[string]any{
		"token":        inviteTok,
		"invite_token": invCreated.InviteToken,
	})
	if respInvLink.StatusCode != http.StatusOK {
		t.Fatalf("Expected 200 linking via invite_token, got %d", respInvLink.StatusCode)
	}
	var linkedStaff User
	db.First(&linkedStaff, invCreated.ID)
	if linkedStaff.ClerkUserID != "user_invite_sub" || linkedStaff.TokenVersion != 2 || linkedStaff.InviteTokenHash != "" {
		t.Fatalf("Expected ClerkUserID set, TokenVersion=2, InviteTokenHash cleared; got %+v", linkedStaff)
	}

	// 8. Rate-limiting returns 429 after 10 requests on /auth/clerk/sync
	got429 := false
	for i := 0; i < 15; i++ {
		if syncPost("/auth/clerk/sync", map[string]any{"token": "bad.tok.val"}).StatusCode == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatalf("Expected /auth/clerk/sync rate limiter to trigger 429 Too Many Requests")
	}
}


