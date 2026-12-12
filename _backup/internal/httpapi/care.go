package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/service"
	"github.com/aaptha-admin-bk-app/internal/store"
)

func registerCareRoutes(api *gin.RouterGroup, cfg config.Config, users *service.Users, clients *service.Clients, care *service.Care) {
	routes := api.Group("/care")
	staffManager := requireRoles(cfg, users, "admin", "hr")
	careTeam := requireRoles(cfg, users, "admin", "hr", "caregiver", "supervisor")
	supervisors := requireRoles(cfg, users, "admin", "hr", "supervisor")
	routes.POST("/assignments", staffManager, createStaffAssignment(care, users))
	routes.GET("/clients/:clientId/assignments", staffManager, listStaffAssignments(care))
	routes.DELETE("/assignments/:assignmentId", staffManager, endStaffAssignment(care))
	routes.GET("/my/visits", careTeam, listMyVisits(care, users))
	routes.GET("/my/clients", careTeam, listMyClients(care, users))
	routes.GET("/notifications", listMyNotifications(care, users))
	routes.PATCH("/notifications/:notificationId", updateMyNotification(care, users))
	clientRoutes := routes.Group("/clients/:clientId")
	clientRoutes.Use(authorizeCareClient(cfg, users, care))
	clientRoutes.GET("/profile", getAssignedClientProfile(clients))
	clientRoutes.GET("/visits", careTeam, listCareVisits(care))
	clientRoutes.POST("/visits", supervisors, scheduleCareVisit(care, users))
	clientRoutes.PATCH("/visits/:visitId/status", careTeam, updateCareVisitStatus(care, users))
	clientRoutes.GET("/medication-schedules", careTeam, listMedicationSchedules(care))
	clientRoutes.POST("/medication-schedules", supervisors, createMedicationSchedule(care, users))
	clientRoutes.PATCH("/medication-schedules/:scheduleId/status", supervisors, updateMedicationScheduleStatus(care))
	clientRoutes.GET("/medication-records", careTeam, listMedicationRecords(care))
	clientRoutes.POST("/medication-records", careTeam, recordMedicationAdministration(care, users))
	clientRoutes.GET("/incidents", careTeam, listClientIncidents(care))
	clientRoutes.POST("/incidents", careTeam, reportClientIncident(care, users))
	clientRoutes.PATCH("/incidents/:incidentId/status", supervisors, updateClientIncidentStatus(care, users))
	clientRoutes.GET("/observations", careTeam, listClientObservations(care))
	clientRoutes.POST("/observations", careTeam, recordClientObservation(care, users))
	clientRoutes.GET("/care-plans", careTeam, listCarePlans(care))
	clientRoutes.POST("/care-plans", supervisors, createCarePlan(care, users))
	clientRoutes.PATCH("/care-plans/:carePlanId/status", supervisors, updateCarePlanStatus(care, users))
	clientRoutes.GET("/contacts", careTeam, listAuthorizedContacts(care))
	clientRoutes.POST("/contacts", supervisors, createAuthorizedContact(care))
	clientRoutes.PATCH("/contacts/:contactId/deactivate", supervisors, deactivateAuthorizedContact(care))
	clientRoutes.GET("/communications", careTeam, listClientCommunications(care))
	clientRoutes.POST("/communications", careTeam, recordClientCommunication(care, users))
	clientRoutes.GET("/service-entries", careTeam, listServiceEntries(care))
	clientRoutes.POST("/service-entries", careTeam, createServiceEntry(care, users))
	clientRoutes.PATCH("/service-entries/:entryId/status", supervisors, updateServiceEntryStatus(care))
	clientRoutes.GET("/service-invoices", supervisors, listServiceInvoices(care))
	clientRoutes.POST("/service-invoices", supervisors, createServiceInvoice(care, users))
	clientRoutes.GET("/service-invoices/:invoiceId/payments", supervisors, listServicePayments(care))
	clientRoutes.POST("/service-invoices/:invoiceId/payments", supervisors, recordServicePayment(care, users))
}

func authorizeCareClient(cfg config.Config, users *service.Users, care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !cfg.AuthEnabled {
			c.Next()
			return
		}
		clientID, err := strconv.ParseInt(c.Param("clientId"), 10, 64)
		if err != nil || clientID < 0 {
			badRequest(c, "clientId must be a non-negative integer.")
			return
		}
		uidValue, _ := c.Get(uidContextKey)
		uid, ok := uidValue.(string)
		if !ok || uid == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
			return
		}
		user, err := users.GetByUID(c.Request.Context(), uid)
		if err != nil {
			if err == store.ErrNotFound {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "This account is not authorized for care access."})
				return
			}
			internalError(c, "Unable to authorize care access.", err)
			return
		}
		if user.AccountStatus != "approved" || user.EmploymentStatus == "deactivated" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "This account is not approved for care access."})
			return
		}
		roles := map[string]bool{}
		for _, role := range append([]string{user.Role}, user.Roles...) {
			for _, value := range strings.Split(role, ",") {
				roles[strings.ToLower(strings.TrimSpace(value))] = true
			}
		}
		if roles["admin"] || roles["hr"] {
			c.Next()
			return
		}
		if !roles["caregiver"] && !roles["supervisor"] {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "A caregiver or supervisor role is required."})
			return
		}
		allowed, err := care.HasClientAccess(c.Request.Context(), user.ID, clientID)
		if err != nil {
			internalError(c, "Unable to verify the care-team assignment.", err)
			return
		}
		if !allowed {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "The assigned client was not found."})
			return
		}
		c.Next()
	}
}

func currentCareActor(c *gin.Context, users *service.Users) (int64, bool) {
	uidValue, _ := c.Get(uidContextKey)
	uid, ok := uidValue.(string)
	if !ok || uid == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required."})
		return 0, false
	}
	if uid == "local-development" {
		return 0, true
	}
	user, err := users.GetByUID(c.Request.Context(), uid)
	if err != nil {
		respondError(c, err, "Unable to load the authenticated employee.")
		return 0, false
	}
	return user.ID, true
}

func routeClientID(c *gin.Context) (int64, bool) {
	return parseNonNegativeID(c, "clientId", "clientId")
}

func createStaffAssignment(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		var item models.StaffClientAssignment
		if err := c.ShouldBindJSON(&item); err != nil {
			badRequest(c, "Invalid staff assignment JSON.")
			return
		}
		if item.UserID < 0 {
			badRequest(c, "userId must be a non-negative integer.")
			return
		}
		target, err := users.GetByID(c.Request.Context(), item.UserID)
		if err != nil {
			respondError(c, err, "Unable to load the assigned employee profile.")
			return
		}
		if target.AccountStatus != "approved" || target.EmploymentStatus == "deactivated" {
			c.AbortWithStatusJSON(http.StatusConflict, gin.H{"error": "Only approved, active employees can be assigned to clients."})
			return
		}
		assignmentRole := strings.ToLower(strings.TrimSpace(item.Role))
		if assignmentRole == "" {
			assignmentRole = "caregiver"
		}
		if !userHasRole(target, assignmentRole) {
			c.AbortWithStatusJSON(http.StatusConflict, gin.H{"error": "The employee must have the matching caregiver or supervisor role before assignment."})
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item.AssignedByUserID = actorID
		created, err := care.AssignStaff(c.Request.Context(), item)
		if err != nil {
			respondError(c, err, "Unable to assign staff to the client.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"assignment": created})
	}
}
func listStaffAssignments(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := routeClientID(c)
		if !ok {
			return
		}
		items, err := care.ListAssignments(c.Request.Context(), id)
		if err != nil {
			respondError(c, err, "Unable to list client assignments.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"assignments": items})
	}
}
func endStaffAssignment(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseNonNegativeID(c, "assignmentId", "assignmentId")
		if !ok {
			return
		}
		if err := care.EndAssignment(c.Request.Context(), id); err != nil {
			respondError(c, err, "Unable to end the staff assignment.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}
func listMyVisits(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		filterID := actorID
		if uidValue, exists := c.Get(uidContextKey); exists {
			if uid, valid := uidValue.(string); valid && uid != "local-development" {
				user, err := users.GetByUID(c.Request.Context(), uid)
				if err != nil {
					respondError(c, err, "Unable to load the authenticated employee.")
					return
				}
				if userHasRole(user, "admin") || userHasRole(user, "hr") {
					filterID = -1
				}
			}
		}
		items, err := care.ListVisits(c.Request.Context(), -1, filterID)
		if err != nil {
			respondError(c, err, "Unable to list scheduled visits.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"visits": items})
	}
}
func userHasRole(user models.UserProfile, expected string) bool {
	expected = strings.ToLower(strings.TrimSpace(expected))
	for _, role := range append([]string{user.Role}, user.Roles...) {
		for _, value := range strings.Split(role, ",") {
			if strings.ToLower(strings.TrimSpace(value)) == expected {
				return true
			}
		}
	}
	return false
}
func listMyClients(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		items, err := care.ListAssignedClients(c.Request.Context(), actorID)
		if err != nil {
			respondError(c, err, "Unable to list assigned clients.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"clients": items})
	}
}
func getAssignedClientProfile(clients *service.Clients) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		client, err := clients.Get(c.Request.Context(), strconv.FormatInt(clientID, 10))
		if err != nil {
			respondError(c, err, "Unable to load the assigned client profile.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"client": client})
	}
}

func listCareVisits(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := routeClientID(c)
		if !ok {
			return
		}
		items, err := care.ListVisits(c.Request.Context(), id, -1)
		if err != nil {
			respondError(c, err, "Unable to list client visits.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"visits": items})
	}
}
func scheduleCareVisit(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		var item models.Visit
		if err := c.ShouldBindJSON(&item); err != nil {
			badRequest(c, "Invalid visit JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item.ClientID, item.CreatedByUserID = clientID, actorID
		created, err := care.ScheduleVisit(c.Request.Context(), item)
		if err != nil {
			respondError(c, err, "Unable to schedule the care visit.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"visit": created})
	}
}
func updateCareVisitStatus(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		visitID, ok := parseNonNegativeID(c, "visitId", "visitId")
		if !ok {
			return
		}
		visit, err := care.GetVisit(c.Request.Context(), visitID)
		if err != nil {
			respondError(c, err, "Unable to load the care visit.")
			return
		}
		if visit.ClientID != clientID {
			c.JSON(http.StatusNotFound, gin.H{"error": "The care visit was not found."})
			return
		}
		var p struct {
			Status  string         `json:"status"`
			Notes   string         `json:"notes"`
			Details map[string]any `json:"details"`
		}
		if err := c.ShouldBindJSON(&p); err != nil {
			badRequest(c, "Invalid visit status JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		updated, err := care.UpdateVisitStatus(c.Request.Context(), visitID, actorID, p.Status, p.Notes, p.Details)
		if err != nil {
			respondError(c, err, "Unable to update the care visit.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"visit": updated})
	}
}
func listMedicationSchedules(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := routeClientID(c)
		if !ok {
			return
		}
		items, err := care.ListMedicationSchedules(c.Request.Context(), id)
		if err != nil {
			respondError(c, err, "Unable to list medication schedules.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"schedules": items})
	}
}
func createMedicationSchedule(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		var item models.MedicationSchedule
		if err := c.ShouldBindJSON(&item); err != nil {
			badRequest(c, "Invalid medication schedule JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item.ClientID, item.EnteredByUserID = clientID, actorID
		created, err := care.CreateMedicationSchedule(c.Request.Context(), item)
		if err != nil {
			respondError(c, err, "Unable to create the medication schedule.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"schedule": created})
	}
}
func listMedicationRecords(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := routeClientID(c)
		if !ok {
			return
		}
		items, err := care.ListMedicationAdministrations(c.Request.Context(), id)
		if err != nil {
			respondError(c, err, "Unable to list medication administration records.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"records": items})
	}
}
func recordMedicationAdministration(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		var item models.MedicationAdministration
		if err := c.ShouldBindJSON(&item); err != nil {
			badRequest(c, "Invalid medication administration JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item.ClientID, item.AdministeredByUserID = clientID, actorID
		created, err := care.RecordMedicationAdministration(c.Request.Context(), item)
		if err != nil {
			respondError(c, err, "Unable to record medication administration.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"record": created})
	}
}
func listClientIncidents(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := routeClientID(c)
		if !ok {
			return
		}
		items, err := care.ListIncidents(c.Request.Context(), id)
		if err != nil {
			respondError(c, err, "Unable to list client incidents.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"incidents": items})
	}
}
func reportClientIncident(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		var item models.ClientIncident
		if err := c.ShouldBindJSON(&item); err != nil {
			badRequest(c, "Invalid client incident JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item.ClientID, item.ReportedByUserID = clientID, actorID
		created, err := care.ReportIncident(c.Request.Context(), item)
		if err != nil {
			respondError(c, err, "Unable to report the client incident.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"incident": created})
	}
}
func updateClientIncidentStatus(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		id, ok := parseNonNegativeID(c, "incidentId", "incidentId")
		if !ok {
			return
		}
		var p struct {
			Status string `json:"status"`
		}
		if err := c.ShouldBindJSON(&p); err != nil {
			badRequest(c, "Invalid incident status JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		if err := care.UpdateIncidentStatus(c.Request.Context(), clientID, id, actorID, p.Status); err != nil {
			respondError(c, err, "Unable to update incident status.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}
func listClientObservations(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := routeClientID(c)
		if !ok {
			return
		}
		items, err := care.ListObservations(c.Request.Context(), id)
		if err != nil {
			respondError(c, err, "Unable to list client observations.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"observations": items})
	}
}
func recordClientObservation(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		var item models.ClientObservation
		if err := c.ShouldBindJSON(&item); err != nil {
			badRequest(c, "Invalid client observation JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item.ClientID, item.RecordedByUserID = clientID, actorID
		created, err := care.RecordObservation(c.Request.Context(), item)
		if err != nil {
			respondError(c, err, "Unable to record the client observation.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"observation": created})
	}
}

func listCarePlans(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		items, err := care.ListCarePlans(c.Request.Context(), clientID)
		if err != nil {
			respondError(c, err, "Unable to list client care plans.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"carePlans": items})
	}
}
func createCarePlan(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		var item models.CarePlan
		if err := c.ShouldBindJSON(&item); err != nil {
			badRequest(c, "Invalid care plan JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item.ClientID, item.CreatedByUserID = clientID, actorID
		created, err := care.CreateCarePlan(c.Request.Context(), item)
		if err != nil {
			respondError(c, err, "Unable to create the care plan.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"carePlan": created})
	}
}
func listAuthorizedContacts(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		items, err := care.ListAuthorizedContacts(c.Request.Context(), clientID)
		if err != nil {
			respondError(c, err, "Unable to list authorized contacts.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"contacts": items})
	}
}
func createAuthorizedContact(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		var item models.AuthorizedContact
		if err := c.ShouldBindJSON(&item); err != nil {
			badRequest(c, "Invalid authorized contact JSON.")
			return
		}
		item.ClientID = clientID
		created, err := care.CreateAuthorizedContact(c.Request.Context(), item)
		if err != nil {
			respondError(c, err, "Unable to create the authorized contact.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"contact": created})
	}
}
func listClientCommunications(care *service.Care) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		items, err := care.ListCommunications(c.Request.Context(), clientID)
		if err != nil {
			respondError(c, err, "Unable to list client communications.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"communications": items})
	}
}
func recordClientCommunication(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		clientID, ok := routeClientID(c)
		if !ok {
			return
		}
		var item models.ClientCommunication
		if err := c.ShouldBindJSON(&item); err != nil {
			badRequest(c, "Invalid client communication JSON.")
			return
		}
		actorID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		item.ClientID, item.InitiatedByUserID = clientID, actorID
		created, err := care.RecordCommunication(c.Request.Context(), item)
		if err != nil {
			respondError(c, err, "Unable to record the client communication.")
			return
		}
		c.JSON(http.StatusCreated, gin.H{"communication": created})
	}
}
func listMyNotifications(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		items, err := care.ListNotifications(c.Request.Context(), userID)
		if err != nil {
			respondError(c, err, "Unable to list notifications.")
			return
		}
		c.JSON(http.StatusOK, gin.H{"notifications": items})
	}
}
func updateMyNotification(care *service.Care, users *service.Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, ok := currentCareActor(c, users)
		if !ok {
			return
		}
		id, ok := parseNonNegativeID(c, "notificationId", "notificationId")
		if !ok {
			return
		}
		var payload struct {
			Status string `json:"status"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			badRequest(c, "Invalid notification status JSON.")
			return
		}
		if err := care.UpdateNotification(c.Request.Context(), userID, id, payload.Status); err != nil {
			respondError(c, err, "Unable to update notification status.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}
