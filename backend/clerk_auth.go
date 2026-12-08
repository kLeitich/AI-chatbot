package main

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

type ClerkJWKS struct {
	Keys []ClerkJSONWebKey `json:"keys"`
}

type ClerkJSONWebKey struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

var (
	clerkJWKSCache     = map[string]*rsa.PublicKey{}
	clerkJWKSCacheMu   sync.RWMutex
	clerkJWKSCacheExp  time.Time
	clerkHTTPClient    = &http.Client{Timeout: 5 * time.Second}
)

// parseRSAPublicKey parses RSA modulus (n) and exponent (e) from Base64URL
func parseRSAPublicKey(nStr, eStr string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(nStr)
	if err != nil {
		return nil, fmt.Errorf("failed to decode modulus: %w", err)
	}

	eBytes, err := base64.RawURLEncoding.DecodeString(eStr)
	if err != nil {
		return nil, fmt.Errorf("failed to decode exponent: %w", err)
	}

	var eInt int
	for _, b := range eBytes {
		eInt = (eInt << 8) | int(b)
	}

	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: eInt,
	}, nil
}

func createUniqueTenantSlug(baseName string) string {
	baseSlug := generateTenantSlug(baseName)
	if len(baseSlug) < 2 {
		baseSlug = "clinic"
	}
	reservedSlugs := map[string]bool{
		"platform": true, "admin": true, "auth": true, "api": true, "root": true,
		"system": true, "default": true, "login": true, "register": true, "settings": true,
		"dashboard": true, "health": true, "embed": true, "book": true, "signup": true,
	}

	candidate := baseSlug
	counter := 1
	for {
		if !reservedSlugs[candidate] {
			var count int64
			db.Model(&Tenant{}).Where("slug = ?", candidate).Count(&count)
			if count == 0 {
				return candidate
			}
		}
		candidate = fmt.Sprintf("%s-%d", baseSlug, counter)
		counter++
	}
}

// fetchClerkJWKS retrieves and caches RSA public keys from Clerk's JWKS endpoint
func fetchClerkPublicKey(kid string, tenant Tenant) (*rsa.PublicKey, error) {
	// Determine Clerk JWKS URL
	jwksURL := os.Getenv("CLERK_JWKS_URL")
	if jwksURL == "" {
		frontendAPI := os.Getenv("CLERK_FRONTEND_API")
		if frontendAPI == "" {
			pubKeyToUse := tenant.ClerkPublishableKey
			if pubKeyToUse == "" {
				pubKeyToUse = os.Getenv("CLERK_PUBLISHABLE_KEY")
			}
			if pubKeyToUse == "" {
				pubKeyToUse = os.Getenv("NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY")
			}
			if pubKeyToUse != "" {
				parts := strings.Split(pubKeyToUse, "_")
				if len(parts) >= 3 {
					decoded, err := base64.RawURLEncoding.DecodeString(parts[2])
					if err != nil {
						decoded, _ = base64.RawStdEncoding.DecodeString(parts[2])
					}
					if len(decoded) > 0 {
						frontendAPI = strings.TrimSuffix(string(decoded), "$")
					}
				}
			}
		}
		if frontendAPI != "" {
			if !strings.HasPrefix(frontendAPI, "http") {
				frontendAPI = "https://" + frontendAPI
			}
			jwksURL = fmt.Sprintf("%s/.well-known/jwks.json", strings.TrimRight(frontendAPI, "/"))
		}
	}

	if jwksURL == "" {
		secretKey := resolveClerkSecretKey(tenant)
		if secretKey != "" {
			jwksURL = "https://api.clerk.com/v1/jwks"
		}
	}

	if jwksURL == "" {
		return nil, errors.New("clerk JWKS URL or CLERK_SECRET_KEY not configured")
	}

	cacheKey := fmt.Sprintf("%s:%s", jwksURL, kid)

	clerkJWKSCacheMu.RLock()
	if time.Now().Before(clerkJWKSCacheExp) {
		if key, exists := clerkJWKSCache[cacheKey]; exists {
			clerkJWKSCacheMu.RUnlock()
			return key, nil
		}
	}
	clerkJWKSCacheMu.RUnlock()

	fetchFromURL := func(targetURL, bearerToken string) (ClerkJWKS, error) {
		req, reqErr := http.NewRequest("GET", targetURL, nil)
		if reqErr != nil {
			return ClerkJWKS{}, reqErr
		}
		if bearerToken != "" {
			req.Header.Set("Authorization", "Bearer "+bearerToken)
		}
		resp, err := clerkHTTPClient.Do(req)
		if err != nil {
			return ClerkJWKS{}, fmt.Errorf("failed to fetch Clerk JWKS: %w", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			return ClerkJWKS{}, fmt.Errorf("clerk JWKS HTTP error %d: %s", resp.StatusCode, string(body))
		}
		var decoded ClerkJWKS
		if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
			return ClerkJWKS{}, err
		}
		return decoded, nil
	}

	secretKey := resolveClerkSecretKey(tenant)
	var bearerForPrimary string
	if strings.HasPrefix(jwksURL, "https://api.clerk.com/") {
		bearerForPrimary = secretKey
	}

	jwks, err := fetchFromURL(jwksURL, bearerForPrimary)
	if err != nil && jwksURL != "https://api.clerk.com/v1/jwks" && secretKey != "" {
		// Fallback to Clerk Backend API JWKS when frontend domain is unreachable or unverified
		if fallbackJWKS, fbErr := fetchFromURL("https://api.clerk.com/v1/jwks", secretKey); fbErr == nil {
			jwks = fallbackJWKS
			jwksURL = "https://api.clerk.com/v1/jwks"
			cacheKey = fmt.Sprintf("%s:%s", jwksURL, kid)
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}

	clerkJWKSCacheMu.Lock()
	defer clerkJWKSCacheMu.Unlock()

	for _, k := range jwks.Keys {
		if pubKey, err := parseRSAPublicKey(k.N, k.E); err == nil {
			cKey := fmt.Sprintf("%s:%s", jwksURL, k.Kid)
			clerkJWKSCache[cKey] = pubKey
		}
	}
	clerkJWKSCacheExp = time.Now().Add(1 * time.Hour)

	if key, exists := clerkJWKSCache[cacheKey]; exists {
		return key, nil
	}

	return nil, fmt.Errorf("key with kid '%s' not found in Clerk JWKS (%s)", kid, jwksURL)
}

var clerkAPIBaseURL = "https://api.clerk.com"

func resolveClerkSecretKey(tenant Tenant) string {
	if val := strings.Trim(strings.TrimSpace(tenant.ClerkSecretKey), "\"'"); val != "" {
		return val
	}
	return strings.Trim(strings.TrimSpace(os.Getenv("CLERK_SECRET_KEY")), "\"'")
}

// fetchClerkUserProfile retrieves the verified primary email and name from Clerk Backend API
// when default session JWTs omit email/name claims.
func fetchClerkUserProfile(clerkUserID string, secretKey string) (string, string, error) {
	if strings.TrimSpace(clerkUserID) == "" || strings.TrimSpace(secretKey) == "" {
		return "", "", errors.New("missing clerk user id or secret key")
	}

	apiURL := fmt.Sprintf("%s/v1/users/%s", strings.TrimRight(clerkAPIBaseURL, "/"), clerkUserID)
	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+secretKey)

	resp, err := clerkHTTPClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", "", fmt.Errorf("clerk users API error %d: %s", resp.StatusCode, string(body))
	}

	var userPayload struct {
		FirstName             string `json:"first_name"`
		LastName              string `json:"last_name"`
		PrimaryEmailAddressID string `json:"primary_email_address_id"`
		EmailAddresses        []struct {
			ID           string `json:"id"`
			EmailAddress string `json:"email_address"`
		} `json:"email_addresses"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&userPayload); err != nil {
		return "", "", err
	}

	var email string
	for _, ea := range userPayload.EmailAddresses {
		if ea.ID != "" && ea.ID == userPayload.PrimaryEmailAddressID {
			email = ea.EmailAddress
			break
		}
	}
	if email == "" && len(userPayload.EmailAddresses) > 0 {
		email = userPayload.EmailAddresses[0].EmailAddress
	}

	fullName := strings.TrimSpace(userPayload.FirstName + " " + userPayload.LastName)
	return email, fullName, nil
}

// validateClerkToken verifies an incoming Clerk session JWT and bridges to Booka User
func validateClerkToken(tokStr string, tenantSlug string, companyName string) (*User, bool, error) {
	u, isNew, _, err := validateClerkTokenWithOptions(tokStr, tenantSlug, companyName, false, true)
	return u, isNew, err
}

func validateClerkTokenWithOptions(tokStr string, tenantSlug string, companyName string, requireLinkConfirm bool, confirmLink bool) (*User, bool, bool, error) {
	// Fast parse unverified to inspect header kid
	token, _, err := new(jwt.Parser).ParseUnverified(tokStr, jwt.MapClaims{})
	if err != nil {
		return nil, false, false, err
	}

	kid, _ := token.Header["kid"].(string)

	var targetTenant Tenant
	if tenantSlug != "" {
		_ = db.Where("slug = ?", tenantSlug).First(&targetTenant).Error
	}

	// Verify using Clerk RSA public key
	validatedTok, err := jwt.Parse(tokStr, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method for Clerk token: %v", t.Header["alg"])
		}
		// If PEM public key is configured directly in env
		if pemKey := os.Getenv("CLERK_PEM_PUBLIC_KEY"); pemKey != "" {
			return jwt.ParseRSAPublicKeyFromPEM([]byte(pemKey))
		}
		return fetchClerkPublicKey(kid, targetTenant)
	})

	if err != nil || !validatedTok.Valid {
		return nil, false, false, fmt.Errorf("clerk token verification failed: %w", err)
	}

	claims, ok := validatedTok.Claims.(jwt.MapClaims)
	if !ok {
		return nil, false, false, errors.New("invalid clerk claims")
	}

	sub, _ := claims["sub"].(string)
	if sub == "" {
		return nil, false, false, errors.New("missing sub claim in clerk token")
	}

	email, _ := claims["email"].(string)
	if email == "" {
		if primaryEmail, ok := claims["primary_email"].(string); ok {
			email = primaryEmail
		} else if emailAddr, ok := claims["email_address"].(string); ok {
			email = emailAddr
		}
	}

	fullName := ""
	if nameVal, ok := claims["name"].(string); ok && nameVal != "" {
		fullName = nameVal
	} else {
		fName, _ := claims["first_name"].(string)
		if fName == "" {
			fName, _ = claims["given_name"].(string)
		}
		lName, _ := claims["last_name"].(string)
		if lName == "" {
			lName, _ = claims["family_name"].(string)
		}
		fullName = strings.TrimSpace(fName + " " + lName)
	}

	// Default Clerk session JWTs only carry sub; fetch email & name from Clerk Backend API when omitted
	if email == "" || fullName == "" {
		if secretKey := resolveClerkSecretKey(targetTenant); secretKey != "" {
			if apiEmail, apiName, profErr := fetchClerkUserProfile(sub, secretKey); profErr == nil {
				if email == "" {
					email = apiEmail
				}
				if fullName == "" {
					fullName = apiName
				}
			} else {
				log.Printf("[CLERK SSO] Failed to fetch Clerk user profile for '%s': %v", sub, profErr)
			}
		}
	}

	linkMatchedUser := func(matched *User) (*User, bool, bool, error) {
		if matched.Status == "disabled" {
			return matched, false, false, nil
		}
		if matched.ClerkUserID != sub && requireLinkConfirm && !confirmLink {
			return matched, false, true, nil
		}
		if matched.ClerkUserID != sub {
			matched.ClerkUserID = sub
			db.Model(matched).Update("clerk_user_id", sub)
		}
		return matched, false, false, nil
	}

	// Multitenant User Resolution & Auto-Registration
	var user User

	if targetTenant.ID > 0 {
		// Scoped explicitly to this clinic practice (e.g. logging into /t/:tenant/login)
		if err := db.Where("clerk_user_id = ? AND tenant_id = ?", sub, targetTenant.ID).First(&user).Error; err == nil {
			return &user, false, false, nil
		}
		if email != "" {
			cleanEmail := strings.ToLower(strings.TrimSpace(email))
			if err := db.Where("LOWER(TRIM(email)) = ? AND tenant_id = ?", cleanEmail, targetTenant.ID).First(&user).Error; err == nil {
				return linkMatchedUser(&user)
			}

			// Auto-provision user under target tenant as staff with default viewer permissions
			newUser := User{
				TenantID:           targetTenant.ID,
				Email:              cleanEmail,
				FullName:           fullName,
				CalendarScope:      "all",
				CanSyncOwnCalendar: true,
				Role:               RoleStaff,
				Status:       "active",
				TokenVersion: 1,
				ClerkUserID:  sub,
			}
			cErr := db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Create(&newUser).Error; err != nil {
					return err
				}
				return assignUserPermissions(tx, newUser.ID, PermissionPresets["viewer"])
			})
			if cErr == nil {
				log.Printf("[CLERK SSO] Auto-provisioned user '%s' under tenant '%s' via Clerk", cleanEmail, targetTenant.Slug)
				return &newUser, true, false, nil
			}
		}
	} else {
		// Global login/signup: check if token claims contain an organization or tenant slug
		if orgSlug, ok := claims["org_slug"].(string); ok && orgSlug != "" {
			_ = db.Where("slug = ?", orgSlug).First(&targetTenant).Error
		} else if tenantClaim, ok := claims["tenant_slug"].(string); ok && tenantClaim != "" {
			_ = db.Where("slug = ?", tenantClaim).First(&targetTenant).Error
		}

		if targetTenant.ID > 0 {
			cleanEmail := strings.ToLower(strings.TrimSpace(email))
			if err := db.Where("clerk_user_id = ? AND tenant_id = ?", sub, targetTenant.ID).First(&user).Error; err == nil {
				return &user, false, false, nil
			}
			if cleanEmail != "" {
				if err := db.Where("LOWER(TRIM(email)) = ? AND tenant_id = ?", cleanEmail, targetTenant.ID).First(&user).Error; err == nil {
					return linkMatchedUser(&user)
				}
				newUser := User{
					TenantID:           targetTenant.ID,
					Email:              cleanEmail,
					FullName:           fullName,
					CalendarScope:      "all",
					CanSyncOwnCalendar: true,
					Role:               RoleStaff,
					Status:       "active",
					TokenVersion: 1,
					ClerkUserID:  sub,
				}
				cErr := db.Transaction(func(tx *gorm.DB) error {
					if err := tx.Create(&newUser).Error; err != nil {
						return err
					}
					return assignUserPermissions(tx, newUser.ID, PermissionPresets["viewer"])
				})
				if cErr == nil {
					return &newUser, true, false, nil
				}
			}
		} else {
			// 1. Match existing user by clerk_user_id across tenants
			if err := db.Where("clerk_user_id = ?", sub).Order("CASE WHEN status = 'active' THEN 0 ELSE 1 END, id ASC").First(&user).Error; err == nil {
				return &user, false, false, nil
			}
			// 2. Match existing user by normalized email across tenants (case-insensitive)
			cleanEmail := strings.ToLower(strings.TrimSpace(email))
			if cleanEmail != "" {
				if err := db.Where("LOWER(TRIM(email)) = ?", cleanEmail).
					Order("CASE WHEN status = 'active' THEN 0 ELSE 1 END, CASE WHEN role = 'tenant_admin' THEN 0 WHEN role = 'platform_admin' THEN 1 ELSE 2 END, id ASC").
					First(&user).Error; err == nil {
					return linkMatchedUser(&user)
				}
			}

			// 3. User is signing up with Google on global /login or /signup: Auto-create their clinic practice!
			if cleanEmail == "" {
				return nil, false, false, errors.New("cannot create practice: missing email in Google/Clerk token")
			}

			practiceName := strings.TrimSpace(companyName)
			if practiceName == "" {
				if fullName != "" {
					practiceName = fmt.Sprintf("%s's Clinic", fullName)
				} else {
					parts := strings.Split(cleanEmail, "@")
					practiceName = fmt.Sprintf("%s Clinic", strings.Title(parts[0]))
				}
			}

			uniqueSlug := createUniqueTenantSlug(practiceName)
			newTenant := Tenant{
				Name:                practiceName,
				Slug:                uniqueSlug,
				BookingLinkEnabled:  true,
				AllowedEmbedOrigins: "[]",
				OnboardingCompleted: false,
				OnboardingStep:      1,
			}
			if err := db.Create(&newTenant).Error; err != nil {
				return nil, false, false, fmt.Errorf("failed to create clinic tenant: %w", err)
			}

			// Seed starter doctors & consultation reasons so their practice chatbot works immediately
			seedSampleData(newTenant.ID)

			newUser := User{
				TenantID:                newTenant.ID,
				Email:                   cleanEmail,
				FullName:                fullName,
				JobTitle:                "Clinic Administrator",
				UserOnboardingCompleted: true,
				CalendarScope:           "all",
				CanSyncOwnCalendar:      true,
				Role:                    RoleTenantAdmin, // Owner/Admin of their practice
				Status:                  "active",
				TokenVersion:            1,
				ClerkUserID:             sub,
			}
			if err := db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Create(&newUser).Error; err != nil {
					return err
				}
				if err := assignUserPermissions(tx, newUser.ID, AllPermissions); err != nil {
					return err
				}
				return GrantSignupCreditsIfEnabledTx(tx, newTenant.ID, "system:clerk_signup")
			}); err != nil {
				return nil, false, false, fmt.Errorf("failed to create admin user: %w", err)
			}

			log.Printf("[CLERK SSO SIGNUP] Successfully registered new clinic practice '%s' (%s) for user '%s'", newTenant.Name, newTenant.Slug, cleanEmail)
			return &newUser, true, false, nil
		}
	}

	return nil, false, false, fmt.Errorf("user for clerk subject '%s' could not be resolved or provisioned", sub)
}

// clerkSyncHandler exchanges an authenticated Clerk session for Booka session and tenant user info
func clerkSyncHandler(c *fiber.Ctx) error {
	tenantSlug := strings.TrimSpace(c.Params("tenant"))

	var req struct {
		Token                   string `json:"token"`
		CompanyName             string `json:"company_name"`
		RequireLinkConfirmation bool   `json:"require_link_confirmation"`
		ConfirmLink             bool   `json:"confirm_link"`
	}
	if err := c.BodyParser(&req); err != nil || strings.TrimSpace(req.Token) == "" {
		// check Authorization header if token not in body
		auth := c.Get("Authorization")
		if strings.HasPrefix(auth, "Bearer ") {
			req.Token = strings.TrimSpace(auth[7:])
		}
	}

	if req.Token == "" {
		return sendError(c, fiber.StatusBadRequest, ErrCodeValidationError, "missing clerk session token")
	}

	user, isNew, linkRequired, err := validateClerkTokenWithOptions(
		req.Token,
		tenantSlug,
		req.CompanyName,
		req.RequireLinkConfirmation,
		req.ConfirmLink,
	)
	if err != nil {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeTokenExpired, fmt.Sprintf("clerk token verification failed: %v", err))
	}

	if user.Status == "disabled" {
		return sendError(c, fiber.StatusUnauthorized, ErrCodeAccountDisabled, "account is disabled; please contact your administrator")
	}

	var tenant Tenant
	if user.TenantID > 0 {
		_ = db.First(&tenant, user.TenantID).Error
	}

	if linkRequired {
		return c.JSON(fiber.Map{
			"link_required": true,
			"provider":      "google",
			"email":         user.Email,
			"tenant": fiber.Map{
				"id":   tenant.ID,
				"slug": tenant.Slug,
				"name": tenant.Name,
			},
			"message": "An account already exists with this email address. Do you want to link your Google account with Booka?",
		})
	}

	// Generate appropriate Booka native JWT token
	var bookaToken string
	if user.Role == RolePlatformAdmin {
		bookaToken, err = createPlatformAdminToken(user.ID, user.Email)
	} else {
		bookaToken, err = createTenantJWTToken(user.ID, user.Email, user.TenantID, user.Role, user.TokenVersion)
	}
	if err != nil {
		return sendError(c, fiber.StatusInternalServerError, ErrCodeServerError, "failed to issue session token")
	}

	var perms []string
	if user.Role == RolePlatformAdmin {
		perms = []string{}
	} else {
		perms = resolveEffectivePermissions(*user)
	}

	return c.JSON(fiber.Map{
		"token":          bookaToken,
		"is_new_account": isNew,
		"user": fiber.Map{
			"id":                   user.ID,
			"email":                user.Email,
			"role":                 user.Role,
			"status":               user.Status,
			"must_change_password": user.MustChangePassword,
			"tenant_id":            user.TenantID,
			"clerk_user_id":        user.ClerkUserID,
			"permissions":          perms,
		},
		"tenant": fiber.Map{
			"id":                   tenant.ID,
			"slug":                 tenant.Slug,
			"name":                 tenant.Name,
			"onboarding_completed": tenant.OnboardingCompleted,
			"onboarding_step":      tenant.OnboardingStep,
		},
	})
}

