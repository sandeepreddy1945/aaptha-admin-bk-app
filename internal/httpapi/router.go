package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	casdoorsdk "github.com/casdoor/casdoor-go-sdk/casdoorsdk"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/googledrive"
	"github.com/aaptha-admin-bk-app/internal/googlegmail"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/service"
	"github.com/aaptha-admin-bk-app/internal/store"
)

// NewRouter registers global middleware and /api/v1/auth/me. Other endpoint routes were removed; originals are in _backup/.
func NewRouter(cfg config.Config, casdoor *casdoorsdk.Client, postgres *store.Postgres, userCache *store.RedisCache, locations *service.Locations, locationQueue *service.LocationQueue, files *store.RustFS, googleDrive *googledrive.Drive, gmailClient *googlegmail.Gmail, invites *service.OnboardingInvites) *gin.Engine {
	router := gin.New()
	router.Use(gin.LoggerWithWriter(logging.Writer()), gin.RecoveryWithWriter(logging.Writer()), cors(cfg))

	api := router.Group("/api/v1")
	api.Use(authenticate(cfg, casdoor))
	api.GET("/auth/me", getCurrentIdentity(casdoor))
	api.GET("/profile", getProfile(cfg, casdoor, postgres, userCache))
	api.POST("/user/profile/:casdoorId/sync", syncUserProfile(cfg, casdoor, postgres, userCache))
	api.POST("/user/profiles/sync", syncUserProfilesBulk(cfg, casdoor, postgres, userCache))
	userProfileRead := requireCasdoorRoles(cfg, casdoor, "admin", "hr")
	api.GET("/user/employees", userProfileRead, listEmployeeDirectory(cfg, postgres, userCache))
	api.GET("/user/profiles", userProfileRead, listUserProfiles(cfg, postgres, userCache))
	api.GET("/user/profiles/by-employee-id/:employeeId", userProfileRead, getUserProfileByEmployeeID(cfg, postgres, userCache))
	api.GET("/user/profiles/by-uid/:uid", userProfileRead, getUserProfileByUID(cfg, postgres, userCache))
	locationRoutes := api.Group("/locations")
	locationRead := requireCasdoorRoles(cfg, casdoor, "admin", "hr")
	locationAdmin := requireCasdoorRoles(cfg, casdoor)
	locationRoutes.GET("", locationRead, listLocations(locations))
	locationRoutes.GET("/by-employee-id/:employeeId", locationRead, listLocationHistory(locations))
	locationRoutes.POST("", locationAdmin, createLocation(locations))
	locationRoutes.POST("/bulk", locationAdmin, createLocations(locations))
	natsLocationRoutes := router.Group("/api/v1/nats/locations", optionalAuthenticate(cfg, casdoor))
	natsLocationWriters := requireCasdoorRolesOrAnonymous(cfg, casdoor, "admin", "hr", "user", "emp", "staff")
	natsLocationRoutes.POST("", natsLocationWriters, enqueueLocation(locationQueue))
	natsLocationRoutes.POST("/bulk", natsLocationWriters, enqueueLocations(locationQueue))
	fileRoutes := api.Group("/files")
	fileRead := requireCasdoorRoles(cfg, casdoor, "admin", "hr")
	fileAdmin := requireCasdoorRoles(cfg, casdoor)
	fileRoutes.GET("/:bucket/*path", fileRead, downloadFile(files))
	fileRoutes.POST("/:bucket/*path", fileAdmin, uploadFile(files))
	driveRoutes := api.Group("/google/drive")
	driveRoutes.GET("/files/*path", fileRead, downloadDriveFile(googleDrive))
	driveRoutes.POST("/files/*path", fileAdmin, uploadDriveFile(googleDrive))
	gmailRoutes := api.Group("/google/gmail")
	gmailRoutes.POST("/send", fileAdmin, sendGmailEmail(gmailClient))
	onboardingRoutes := api.Group("/onboarding/invites")
	onboardingRoutes.POST("", requireCasdoorRoles(cfg, casdoor, "admin", "hr"), inviteEmployee(invites))
	return router
}

func getCurrentIdentity(casdoor *casdoorsdk.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		accessToken := c.GetString(accessTokenContextKey)
		if strings.TrimSpace(accessToken) == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
			return
		}
		user, err := casdoor.WithAccessToken(accessToken).GetAccount()
		if err != nil {
			internalError(c, "Unable to load the Casdoor account.", err)
			return
		}
		if user == nil {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The Casdoor account was not found."})
			return
		}
		user.Password = ""
		user.PasswordSalt = ""
		c.JSON(http.StatusOK, user)
	}
}

func internalError(c *gin.Context, message string, cause ...error) {
	if len(cause) > 0 && cause[0] != nil {
		logging.Errorf("%s: %v", message, cause[0])
	} else {
		logging.Errorf("%s", message)
	}
	c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": message})
}

func badRequest(c *gin.Context, message string) {
	c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": message})
}
