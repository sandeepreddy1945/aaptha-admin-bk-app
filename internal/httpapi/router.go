package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	casdoorsdk "github.com/casdoor/casdoor-go-sdk/casdoorsdk"
	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/remotecfg"
	"github.com/aaptha-admin-bk-app/internal/service"
	"github.com/aaptha-admin-bk-app/internal/store"
)

func NewRouter(cfg config.Config, casdoor *casdoorsdk.Client, users *service.Users, clients *service.Clients, clientFiles *service.ClientFiles, billing *service.Billing, onboarding *service.Onboarding, care *service.Care, inquiries *service.ContactInquiries, workflowItems *service.WorkflowItems, identifiers *service.Identifiers, addresses *service.Addresses, locations *service.Locations, remoteConfig *remotecfg.Service) *gin.Engine {
	router := gin.New()
	router.Use(gin.LoggerWithWriter(logging.Writer()), gin.RecoveryWithWriter(logging.Writer()), cors(cfg))
	router.GET("/healthz", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) })

	router.POST("/api/v1/contact-queries", publicContactInquiry(inquiries))
	api := router.Group("/api/v1")
	api.Use(authenticate(cfg, casdoor))
	userRead := requireRoles(cfg, users, "admin", "hr")
	userWrite := requireRoles(cfg, users, "admin", "hr")
	adminOnly := requireRoles(cfg, users, "admin")
	api.GET("/remote-config", getRemoteConfig(remoteConfig))
	api.GET("/auth/me", getCurrentIdentity(users))
	registerOnboardingRoutes(api, cfg, users, onboarding)
	registerCareRoutes(api, cfg, users, clients, care)
	registerContactInquiryRoutes(api, cfg, users, inquiries)
	registerWorkflowItemRoutes(api, cfg, users, workflowItems)
	api.POST("/ids/generate", adminOnly, generatePublicID(identifiers))

	userRoutes := api.Group("/users")
	userRoutes.GET("", userRead, listUsers(users))
	userRoutes.GET("/by-id/:id", userRead, getUserByID(users))
	userRoutes.GET("/by-employee-id/:employeeId", userRead, getUserByEmployeeID(users))
	userRoutes.GET("/:emailId", userRead, getUser(users))
	userRoutes.GET("/:emailId/profile", profileAccess(cfg, users), getOwnProfile(users))
	userRoutes.PATCH("/:emailId/profile", profileAccess(cfg, users), updateOwnProfile(users))
	userRoutes.POST("", adminOnly, createUser(users))
	userRoutes.PATCH("/:emailId/roles", adminOnly, setUserRoles(users))
	userRoutes.POST("/deactivate-by-employee-id", adminOnly, deactivateByEmployeeID(users))
	userRoutes.POST("/activate-by-employee-id", adminOnly, activateByEmployeeID(users))
	userRoutes.PUT("/:emailId", userWrite, updateUser(users))
	userRoutes.PATCH("/:emailId", userWrite, updateUser(users))
	userRoutes.DELETE("/:emailId", adminOnly, deleteUser(users))
	userRoutes.POST("/bulk", adminOnly, bulkUploadUsers(cfg, users))
	userRoutes.GET("/by-id/:id/addresses", profileAccess(cfg, users), listUserAddresses(addresses))
	userRoutes.POST("/by-id/:id/addresses", profileAccess(cfg, users), createUserAddress(addresses))
	userRoutes.PUT("/by-id/:id/addresses/:addressId", profileAccess(cfg, users), replaceUserAddress(addresses))
	userRoutes.DELETE("/by-id/:id/addresses/:addressId", profileAccess(cfg, users), deleteUserAddress(addresses))

	locationRoutes := api.Group("/locations")
	locationRoutes.GET("", userRead, listLocations(locations))
	locationRoutes.GET("/:id", userRead, getLocation(locations))
	locationRoutes.POST("", adminOnly, createLocation(locations))
	locationRoutes.PUT("/:id", adminOnly, updateLocation(locations))
	locationRoutes.DELETE("/:id", adminOnly, deleteLocation(locations))

	clientRoutes := api.Group("/clients")
	clientAccess := requireRoles(cfg, users, "admin")
	clientRoutes.GET("", clientAccess, listClients(clients))
	clientRoutes.POST("", clientAccess, createClient(clients))
	clientRoutes.GET("/:id", clientAccess, getClient(clients))
	clientRoutes.PUT("/:id", clientAccess, replaceClient(clients))
	clientRoutes.PATCH("/:id", clientAccess, patchClient(clients))
	clientRoutes.GET("/:id/files", clientAccess, listClientFiles(clientFiles))
	clientRoutes.POST("/:id/files", clientAccess, uploadClientFile(cfg, clientFiles))
	clientRoutes.GET("/:id/files/:fileId", clientAccess, downloadClientFile(clientFiles))
	clientRoutes.DELETE("/:id/files/:fileId", clientAccess, deleteClientFile(clientFiles))
	clientRoutes.POST("/:id/invoices/:invoiceId/pdf", clientAccess, generateClientInvoice(billing))
	clientRoutes.POST("/:id/quotations/:quotationId/pdf", clientAccess, generateClientQuotation(billing))
	clientRoutes.GET("/:id/addresses", adminOnly, listClientAddresses(addresses))
	clientRoutes.POST("/:id/addresses", adminOnly, createClientAddress(addresses))

	addressRoutes := api.Group("/addresses")
	addressRoutes.GET("/:id", adminOnly, getAddress(addresses))
	addressRoutes.PUT("/:id", adminOnly, replaceAddress(addresses))
	addressRoutes.PATCH("/:id", adminOnly, patchAddress(addresses))
	addressRoutes.DELETE("/:id", adminOnly, deleteAddress(addresses))
	return router
}

func getRemoteConfig(remoteConfig *remotecfg.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, _ := c.Get(uidContextKey)
		snapshot, err := remoteConfig.Get(c.Request.Context(), map[string]any{"uid": uid})
		if err != nil {
			logging.Errorf("Firebase Remote Config unavailable; serving fallback values: %v", err)
		}
		c.JSON(http.StatusOK, snapshot)
	}
}

func getCurrentIdentity(users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		uidValue, _ := c.Get(uidContextKey)
		uid, _ := uidValue.(string)
		claims, _ := c.Get(tokenContextKey)
		roles := extractRoles(claims)
		profile, err := users.GetByUID(c.Request.Context(), uid)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			internalError(c, "Unable to load the authenticated profile.", err)
			return
		}
		email := ""
		accountStatus := ""
		employmentStatus := ""
		if err == nil {
			email = profile.Email
			accountStatus = profile.AccountStatus
			employmentStatus = profile.EmploymentStatus
			for _, role := range append([]string{profile.Role}, profile.Roles...) {
				addRoleValues(roles, role)
			}
		}
		if claimMap, ok := claims.(map[string]interface{}); ok && email == "" {
			if claimEmail, ok := claimMap["email"].(string); ok {
				email = claimEmail
			}
		}
		roleList := make([]string, 0, len(roles))
		for role := range roles {
			roleList = append(roleList, role)
		}
		sort.Strings(roleList)
		c.JSON(http.StatusOK, gin.H{
			"uid": uid, "email": email, "roles": roleList,
			"accountStatus": accountStatus, "employmentStatus": employmentStatus,
		})
	}
}

type updateRolesRequest struct {
	Roles []string `json:"roles"`
}

type employeeIDRequest struct {
	EmployeeID string `json:"employeeId"`
}

type generatePublicIDRequest struct {
	Prefix string `json:"prefix"`
}

func generatePublicID(identifiers *service.Identifiers) gin.HandlerFunc {
	return func(c *gin.Context) {
		var payload generatePublicIDRequest
		if err := c.ShouldBindJSON(&payload); err != nil {
			badRequest(c, "Invalid ID generation JSON; prefix is required.")
			return
		}
		id, err := identifiers.Generate(c.Request.Context(), payload.Prefix)
		if err != nil {
			respondError(c, err, "Unable to generate the ID.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"id": id})
	}
}

func getUserByID(users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id < 0 {
			badRequest(c, "User id must be a non-negative integer.")
			return
		}
		user, err := users.GetByID(c.Request.Context(), id)
		if err != nil {
			respondError(c, err, "Unable to load the user profile.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"user": user})
	}
}

func getUserByEmployeeID(users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := users.GetByEmployeeID(c.Request.Context(), c.Param("employeeId"))
		if err != nil {
			respondError(c, err, "Unable to load the employee profile.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"user": user})
	}
}

func setUserRoles(users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		var payload updateRolesRequest
		if err := c.ShouldBindJSON(&payload); err != nil {
			badRequest(c, "Invalid roles JSON; expected a roles array.")
			return
		}
		actorUID, _ := c.Get(uidContextKey)
		user, err := users.SetRoles(c.Request.Context(), actorUID.(string), c.Param("emailId"), payload.Roles)
		if err != nil {
			respondError(c, err, "Unable to update user roles.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"user": user})
	}
}

func deactivateByEmployeeID(users *service.Users) gin.HandlerFunc {
	return employeeStatusHandler(users, true)
}

func activateByEmployeeID(users *service.Users) gin.HandlerFunc {
	return employeeStatusHandler(users, false)
}

func employeeStatusHandler(users *service.Users, deactivate bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var payload employeeIDRequest
		if err := c.ShouldBindJSON(&payload); err != nil {
			badRequest(c, "Invalid employee JSON; employeeId is required.")
			return
		}
		var user models.UserProfile
		var err error
		if deactivate {
			actorUID, _ := c.Get(uidContextKey)
			user, err = users.DeactivateByEmployeeID(c.Request.Context(), payload.EmployeeID, actorUID.(string))
		} else {
			user, err = users.ActivateByEmployeeID(c.Request.Context(), payload.EmployeeID)
		}
		if err != nil {
			respondError(c, err, "Unable to update employee status.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"user": user})
	}
}

func listUsers(users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, err := users.List(c.Request.Context())
		if err != nil {
			internalError(c, "Unable to list user profiles.", err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"users": result})
	}
}

func getUser(users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, err := users.Get(c.Request.Context(), c.Param("emailId"))
		if err != nil {
			respondError(c, err, "Unable to load the user profile.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"user": result})
	}
}

func createUser(users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		var user models.UserProfile
		if err := c.ShouldBindJSON(&user); err != nil {
			badRequest(c, "Invalid user profile JSON.")
			return
		}
		if err := users.Create(c.Request.Context(), user); err != nil {
			respondError(c, err, "Unable to create the user profile.")
			return
		}
		user, err := users.Get(c.Request.Context(), user.EmailID)
		if err != nil {
			internalError(c, "The profile was saved but could not be loaded.", err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"user": user})
	}
}

func updateUser(users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		var user models.UserProfile
		if err := c.ShouldBindJSON(&user); err != nil {
			badRequest(c, "Invalid user profile JSON.")
			return
		}
		user.EmailID = c.Param("emailId")
		if err := users.Update(c.Request.Context(), user); err != nil {
			respondError(c, err, "Unable to update the user profile.")
			return
		}
		user, err := users.Get(c.Request.Context(), c.Param("emailId"))
		if err != nil {
			internalError(c, "The profile was updated but could not be loaded.", err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"user": user})
	}
}

func getOwnProfile(users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := users.Get(c.Request.Context(), c.Param("emailId"))
		if err != nil {
			respondError(c, err, "Unable to load the user profile.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"user": ownProfilePayload(user)})
	}
}

func ownProfilePayload(user models.UserProfile) gin.H {
	var digits strings.Builder
	for _, value := range user.AadhaarNumber {
		if value >= '0' && value <= '9' {
			digits.WriteRune(value)
		}
	}
	aadhaarMasked := ""
	if value := digits.String(); value != "" {
		if len(value) > 4 {
			value = value[len(value)-4:]
		}
		aadhaarMasked = "•••• •••• " + value
	}

	return gin.H{
		"id": user.ID, "publicId": user.PublicID,
		"uid": user.UID, "emailId": user.EmailID,
		"firstName": user.FirstName, "middleName": user.MiddleName, "lastName": user.LastName,
		"alternateEmail": user.AlternateEmail, "primaryPhone": user.PrimaryPhone,
		"secondaryPhone": user.SecondaryPhone, "address": user.Address,
		"employeeId": user.EmployeeID, "aadhaarMasked": aadhaarMasked,
	}
}

type ownProfileUpdateRequest struct {
	FirstName      string  `json:"firstName"`
	MiddleName     string  `json:"middleName"`
	LastName       string  `json:"lastName"`
	AlternateEmail string  `json:"alternateEmail"`
	PrimaryPhone   string  `json:"primaryPhone"`
	SecondaryPhone string  `json:"secondaryPhone"`
	LegacyAddress  *string `json:"legacyAddress"`
}

func updateOwnProfile(users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		var payload ownProfileUpdateRequest
		if err := c.ShouldBindJSON(&payload); err != nil {
			badRequest(c, "Invalid editable profile JSON.")
			return
		}

		user, err := users.Get(c.Request.Context(), c.Param("emailId"))
		if err != nil {
			respondError(c, err, "Unable to load the user profile.")
			return
		}
		user.FirstName = payload.FirstName
		user.MiddleName = payload.MiddleName
		user.LastName = payload.LastName
		user.AlternateEmail = payload.AlternateEmail
		user.PrimaryPhone = payload.PrimaryPhone
		user.SecondaryPhone = payload.SecondaryPhone
		if payload.LegacyAddress != nil {
			user.Address = *payload.LegacyAddress
		}

		if err := users.Update(c.Request.Context(), user); err != nil {
			respondError(c, err, "Unable to update the user profile.")
			return
		}
		user, err = users.Get(c.Request.Context(), c.Param("emailId"))
		if err != nil {
			internalError(c, "The profile was updated but could not be loaded.", err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"user": ownProfilePayload(user)})
	}
}

func deleteUser(users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := users.Delete(c.Request.Context(), c.Param("emailId")); err != nil {
			respondError(c, err, "Unable to delete the user profile.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func bulkUploadUsers(cfg config.Config, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, cfg.MaxCSVBytes)
		file, _, err := c.Request.FormFile("file")
		if err != nil {
			status := http.StatusBadRequest
			if isMaxBytesError(err) {
				status = http.StatusRequestEntityTooLarge
			}
			c.AbortWithStatusJSON(status, gin.H{"error": "Upload a CSV file in the multipart field named 'file'."})
			return
		}
		defer file.Close()
		result, err := users.BulkUpload(c.Request.Context(), file, cfg.MaxCSVRows)
		if err != nil {
			if isMaxBytesError(err) {
				c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "CSV upload exceeds the configured size limit."})
				return
			}
			respondError(c, err, "Unable to import user profiles.")
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

func isMaxBytesError(err error) bool {
	var maxBytesError *http.MaxBytesError
	return errors.As(err, &maxBytesError)
}

func listLocations(locations *service.Locations) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, err := locations.List(c.Request.Context())
		if err != nil {
			internalError(c, "Unable to list locations.", err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"locations": result})
	}
}

func getLocation(locations *service.Locations) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, err := locations.Get(c.Request.Context(), c.Param("id"))
		if err != nil {
			respondError(c, err, "Unable to load the location.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"location": result})
	}
}

func createLocation(locations *service.Locations) gin.HandlerFunc {
	return func(c *gin.Context) {
		var location models.Location
		if err := c.ShouldBindJSON(&location); err != nil {
			badRequest(c, "Invalid location JSON.")
			return
		}
		location, err := locations.Create(c.Request.Context(), location)
		if err != nil {
			respondError(c, err, "Unable to create the location.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"location": location})
	}
}

func updateLocation(locations *service.Locations) gin.HandlerFunc {
	return func(c *gin.Context) {
		var location models.Location
		if err := c.ShouldBindJSON(&location); err != nil {
			badRequest(c, "Invalid location JSON.")
			return
		}
		location, err := locations.Update(c.Request.Context(), c.Param("id"), location)
		if err != nil {
			respondError(c, err, "Unable to update the location.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"location": location})
	}
}

func deleteLocation(locations *service.Locations) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := locations.Delete(c.Request.Context(), c.Param("id")); err != nil {
			respondError(c, err, "Unable to delete the location.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func listClients(clients *service.Clients) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, err := clients.List(c.Request.Context())
		if err != nil {
			internalError(c, "Unable to list client profiles.", err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"clients": result})
	}
}

func getClient(clients *service.Clients) gin.HandlerFunc {
	return func(c *gin.Context) {
		client, err := clients.Get(c.Request.Context(), c.Param("id"))
		if err != nil {
			respondError(c, err, "Unable to load the client profile.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"client": client})
	}
}

func createClient(clients *service.Clients) gin.HandlerFunc {
	return func(c *gin.Context) {
		var client models.Client
		if err := c.ShouldBindJSON(&client); err != nil {
			badRequest(c, "Invalid client profile JSON.")
			return
		}
		client, err := clients.Create(c.Request.Context(), client)
		if err != nil {
			respondError(c, err, "Unable to create the client profile.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"client": client})
	}
}

func replaceClient(clients *service.Clients) gin.HandlerFunc {
	return func(c *gin.Context) {
		var client models.Client
		if err := c.ShouldBindJSON(&client); err != nil {
			badRequest(c, "Invalid client profile JSON.")
			return
		}
		if client.ID != 0 && strconv.FormatInt(client.ID, 10) != c.Param("id") {
			badRequest(c, "Client id in the body must match the URL.")
			return
		}
		client, err := clients.Replace(c.Request.Context(), c.Param("id"), client)
		if err != nil {
			respondError(c, err, "Unable to replace the client profile.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"client": client})
	}
}

func patchClient(clients *service.Clients) gin.HandlerFunc {
	return func(c *gin.Context) {
		var changes map[string]json.RawMessage
		if err := c.ShouldBindJSON(&changes); err != nil {
			badRequest(c, "Invalid client patch JSON.")
			return
		}
		client, err := clients.Patch(c.Request.Context(), c.Param("id"), changes)
		if err != nil {
			respondError(c, err, "Unable to patch the client profile.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"client": client})
	}
}

func listClientAddresses(addresses *service.Addresses) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, err := addresses.ListForClient(c.Request.Context(), c.Param("id"))
		if err != nil {
			respondError(c, err, "Unable to list client addresses.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"addresses": result})
	}
}

func createClientAddress(addresses *service.Addresses) gin.HandlerFunc {
	return func(c *gin.Context) {
		var address models.Address
		if err := c.ShouldBindJSON(&address); err != nil {
			badRequest(c, "Invalid address JSON.")
			return
		}
		address, err := addresses.CreateForClient(c.Request.Context(), c.Param("id"), address)
		if err != nil {
			respondError(c, err, "Unable to create the client address.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"address": address})
	}
}

func listUserAddresses(addresses *service.Addresses) gin.HandlerFunc {
	return func(c *gin.Context) {
		result, err := addresses.ListForUser(c.Request.Context(), c.Param("id"))
		if err != nil {
			respondError(c, err, "Unable to list user addresses.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"addresses": result})
	}
}

func createUserAddress(addresses *service.Addresses) gin.HandlerFunc {
	return func(c *gin.Context) {
		var address models.Address
		if err := c.ShouldBindJSON(&address); err != nil {
			badRequest(c, "Invalid address JSON.")
			return
		}
		address, err := addresses.CreateForUser(c.Request.Context(), c.Param("id"), address)
		if err != nil {
			respondError(c, err, "Unable to create the user address.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"address": address})
	}
}

func getOwnedUserAddress(c *gin.Context, addresses *service.Addresses) (models.Address, bool) {
	address, err := addresses.Get(c.Request.Context(), c.Param("addressId"))
	if err != nil {
		respondError(c, err, "Unable to load the user address.")
		return models.Address{}, false
	}
	userID, parseErr := strconv.ParseInt(c.Param("id"), 10, 64)
	if parseErr != nil || address.UserID == nil || *address.UserID != userID {
		c.JSON(http.StatusNotFound, gin.H{"error": "The user address was not found."})
		return models.Address{}, false
	}
	return address, true
}

func replaceUserAddress(addresses *service.Addresses) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, ok := getOwnedUserAddress(c, addresses); !ok {
			return
		}
		var address models.Address
		if err := c.ShouldBindJSON(&address); err != nil {
			badRequest(c, "Invalid address JSON.")
			return
		}
		address, err := addresses.Replace(c.Request.Context(), c.Param("addressId"), address)
		if err != nil {
			respondError(c, err, "Unable to update the user address.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"address": address})
	}
}

func deleteUserAddress(addresses *service.Addresses) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, ok := getOwnedUserAddress(c, addresses); !ok {
			return
		}
		if err := addresses.Delete(c.Request.Context(), c.Param("addressId")); err != nil {
			respondError(c, err, "Unable to delete the user address.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func getAddress(addresses *service.Addresses) gin.HandlerFunc {
	return func(c *gin.Context) {
		address, err := addresses.Get(c.Request.Context(), c.Param("id"))
		if err != nil {
			respondError(c, err, "Unable to load the address.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"address": address})
	}
}

func replaceAddress(addresses *service.Addresses) gin.HandlerFunc {
	return func(c *gin.Context) {
		var address models.Address
		if err := c.ShouldBindJSON(&address); err != nil {
			badRequest(c, "Invalid address JSON.")
			return
		}
		address, err := addresses.Replace(c.Request.Context(), c.Param("id"), address)
		if err != nil {
			respondError(c, err, "Unable to replace the address.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"address": address})
	}
}

func patchAddress(addresses *service.Addresses) gin.HandlerFunc {
	return func(c *gin.Context) {
		var changes map[string]json.RawMessage
		if err := c.ShouldBindJSON(&changes); err != nil {
			badRequest(c, "Invalid address patch JSON.")
			return
		}
		address, err := addresses.Patch(c.Request.Context(), c.Param("id"), changes)
		if err != nil {
			respondError(c, err, "Unable to patch the address.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"address": address})
	}
}

func deleteAddress(addresses *service.Addresses) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := addresses.Delete(c.Request.Context(), c.Param("id")); err != nil {
			respondError(c, err, "Unable to delete the address.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func respondError(c *gin.Context, err error, fallback string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, store.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrPartialMutation):
		c.JSON(http.StatusBadGateway, gin.H{"error": "Partial mutation: the affected record may be in an inconsistent state; verify it before retrying."})
	case errors.Is(err, service.ErrValidation):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrStorageUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Client file storage is not configured."})
	case errors.Is(err, service.ErrInvoiceStorageUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Invoice PDF storage is not configured."})
	case errors.Is(err, service.ErrOnboardingStorageUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Onboarding document storage is not configured."})
	default:
		internalError(c, fallback, err)
	}
}

func badRequest(c *gin.Context, message string) {
	c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": message})
}

func internalError(c *gin.Context, message string, cause ...error) {
	if len(cause) > 0 && cause[0] != nil {
		logging.Errorf("%s: %v", message, cause[0])
	} else {
		logging.Errorf("%s", message)
	}
	c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": message})
}
