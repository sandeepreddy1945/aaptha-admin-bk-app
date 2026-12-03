package mcptools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/aaptha-admin-bk-app/internal/config"
	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/aaptha-admin-bk-app/internal/models"
	"github.com/aaptha-admin-bk-app/internal/service"
	"github.com/aaptha-admin-bk-app/internal/store"
)

type userTools struct {
	users          *service.Users
	maxCSVBytes    int64
	maxCSVRows     int
	operatorUID    string
	allowMutations bool
}

func RegisterUserTools(ctx context.Context, server *mcpserver.MCPServer, users *service.Users, cfg config.Config) error {
	tools := &userTools{
		users:          users,
		maxCSVBytes:    cfg.MaxCSVBytes,
		maxCSVRows:     cfg.MaxCSVRows,
		operatorUID:    strings.TrimSpace(cfg.MCPOperatorUID),
		allowMutations: cfg.MCPAllowMutations,
	}
	if tools.allowMutations {
		if tools.operatorUID == "" {
			return errors.New("AAPTHA_MCP_OPERATOR_UID is required when AAPTHA_MCP_ALLOW_MUTATIONS=true")
		}
		if err := tools.authorizeOperator(ctx); err != nil {
			return fmt.Errorf("validate MCP operator: %w", err)
		}
	}

	server.AddTool(mcp.NewTool("users_list",
		mcp.WithDescription("List all employee profiles. Results may include phone, address, and Aadhaar data; invoke only when that personal data is necessary."),
	), tools.list)
	server.AddTool(mcp.NewTool("user_get_by_email",
		mcp.WithDescription("Read one employee profile by email address. The result may include sensitive personal data."),
		mcp.WithString("emailId", mcp.Required(), mcp.Description("Profile email ID.")),
	), tools.getByEmail)
	server.AddTool(mcp.NewTool("user_get_by_employee_id",
		mcp.WithDescription("Read one employee profile by employee ID. Duplicate employee IDs are reported as a conflict rather than selecting an arbitrary profile."),
		mcp.WithString("employeeId", mcp.Required(), mcp.Description("Employee identifier stored in the profile.")),
	), tools.getByEmployeeID)

	if tools.allowMutations {
		tools.registerMutationTools(server)
	}
	return nil
}

func (t *userTools) registerMutationTools(server *mcpserver.MCPServer) {
	server.AddTool(mcp.NewTool("user_create",
		mcp.WithDescription("Create an employee profile. The access role defaults to employee and account status defaults to approved; change roles only with user_set_roles. Requires MCP mutations to be enabled and the configured operator to be an approved admin."),
		mcp.WithString("emailId", mcp.Required(), mcp.Description("Unique email address for the profile.")),
		mcp.WithString("uid", mcp.Description("Optional Firebase Auth UID to link to this profile.")),
		mcp.WithString("firstName", mcp.Description("Employee first name; firstName or displayName is required.")),
		mcp.WithString("middleName", mcp.Description("Employee middle name.")),
		mcp.WithString("lastName", mcp.Description("Optional employee last name; single-name profiles are supported.")),
		mcp.WithString("alternateEmail", mcp.Description("Optional alternate email address.")),
		mcp.WithString("primaryPhone", mcp.Description("Primary phone number.")),
		mcp.WithString("secondaryPhone", mcp.Description("Secondary phone number.")),
		mcp.WithString("phoneNumber", mcp.Description("Legacy phone number field, if required by the client.")),
		mcp.WithString("address", mcp.Description("Employee address.")),
		mcp.WithString("employeeId", mcp.Description("Employee identifier.")),
		mcp.WithString("aadhaarNumber", mcp.Description("Highly sensitive Aadhaar number; supply only when required.")),
		mcp.WithString("displayName", mcp.Description("Firebase display name, if available.")),
		mcp.WithString("photoURL", mcp.Description("Firebase profile photo URL, if available.")),
	), t.create)

	server.AddTool(mcp.NewTool("user_update",
		mcp.WithDescription("Update the supplied employee profile fields. Omitted fields are preserved. Access roles and account status are not changed by this tool; use user_set_roles or the employee status tools. Requires an approved admin operator."),
		mcp.WithString("emailId", mcp.Required(), mcp.Description("Email ID identifying the profile to update.")),
		mcp.WithString("firstName", mcp.Description("Replacement first name.")),
		mcp.WithString("middleName", mcp.Description("Replacement middle name.")),
		mcp.WithString("lastName", mcp.Description("Replacement last name.")),
		mcp.WithString("alternateEmail", mcp.Description("Replacement alternate email.")),
		mcp.WithString("primaryPhone", mcp.Description("Replacement primary phone.")),
		mcp.WithString("secondaryPhone", mcp.Description("Replacement secondary phone.")),
		mcp.WithString("phoneNumber", mcp.Description("Replacement legacy phone number.")),
		mcp.WithString("address", mcp.Description("Replacement address.")),
		mcp.WithString("employeeId", mcp.Description("Replacement employee identifier.")),
		mcp.WithString("aadhaarNumber", mcp.Description("Replacement Aadhaar number; highly sensitive.")),
		mcp.WithString("displayName", mcp.Description("Replacement display name.")),
		mcp.WithString("photoURL", mcp.Description("Replacement profile photo URL.")),
	), t.update)

	server.AddTool(mcp.NewTool("user_delete",
		mcp.WithDescription("Permanently delete the PostgreSQL profile and minimal Firestore identity/access document. This does not delete or disable the Firebase Authentication account. Requires confirm=true and an approved admin operator."),
		mcp.WithString("emailId", mcp.Required(), mcp.Description("Email ID of the profile to delete.")),
		mcp.WithBoolean("confirm", mcp.Required(), mcp.Description("Must be true to confirm deletion of the profile document.")),
	), t.delete)

	server.AddTool(mcp.NewTool("user_set_roles",
		mcp.WithDescription("Replace the employee's access roles. Allowed roles are admin, hr, and employee. This may grant or revoke administrative access; requires confirm=true and an approved admin operator."),
		mcp.WithString("emailId", mcp.Required(), mcp.Description("Email ID of the profile whose roles will be changed.")),
		mcp.WithArray("roles", mcp.Required(), mcp.Description("Complete replacement role set; at least one role is required."), mcp.Items(map[string]any{"type": "string", "enum": []string{"admin", "hr", "employee"}})),
		mcp.WithBoolean("confirm", mcp.Required(), mcp.Description("Must be true to confirm this access-role change.")),
	), t.setRoles)

	server.AddTool(mcp.NewTool("employee_deactivate",
		mcp.WithDescription("Deactivate an employee by employee ID. Blocks application access and disables the associated Firebase Auth account. Requires confirm=true and an approved admin operator."),
		mcp.WithString("employeeId", mcp.Required(), mcp.Description("Employee identifier to deactivate.")),
		mcp.WithBoolean("confirm", mcp.Required(), mcp.Description("Must be true to confirm deactivation.")),
	), t.deactivate)
	server.AddTool(mcp.NewTool("employee_activate",
		mcp.WithDescription("Reactivate an employee previously deactivated by this workflow. Restores its previous account status and enables Firebase Auth. Requires confirm=true and an approved admin operator."),
		mcp.WithString("employeeId", mcp.Required(), mcp.Description("Employee identifier to reactivate.")),
		mcp.WithBoolean("confirm", mcp.Required(), mcp.Description("Must be true to confirm reactivation.")),
	), t.activate)

	server.AddTool(mcp.NewTool("users_bulk_upload_csv",
		mcp.WithDescription("Bulk upsert user profiles from CSV text using the same column rules as the HTTP upload endpoint. This can change profile access roles; provide only trusted CSV content and set confirm=true. Requires an approved admin operator."),
		mcp.WithString("csv", mcp.Required(), mcp.Description("Complete CSV text including its header row."), mcp.MaxLength(int(t.maxCSVBytes))),
		mcp.WithBoolean("confirm", mcp.Required(), mcp.Description("Must be true to confirm the bulk upsert.")),
	), t.bulkUpload)
}

func (t *userTools) list(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	users, err := t.users.List(ctx)
	if err != nil {
		return toolFailure("users_list", err), nil
	}
	return jsonResult(users)
}

func (t *userTools) getByEmail(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	emailID, err := request.RequireString("emailId")
	if err != nil {
		return argumentFailure(err), nil
	}
	user, err := t.users.Get(ctx, emailID)
	if err != nil {
		return toolFailure("user_get_by_email", err), nil
	}
	return jsonResult(user)
}

func (t *userTools) getByEmployeeID(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	employeeID, err := request.RequireString("employeeId")
	if err != nil {
		return argumentFailure(err), nil
	}
	user, err := t.users.GetByEmployeeID(ctx, employeeID)
	if err != nil {
		return toolFailure("user_get_by_employee_id", err), nil
	}
	return jsonResult(user)
}

type createUserArgs struct {
	EmailID        string `json:"emailId"`
	UID            string `json:"uid"`
	FirstName      string `json:"firstName"`
	MiddleName     string `json:"middleName"`
	LastName       string `json:"lastName"`
	AlternateEmail string `json:"alternateEmail"`
	PrimaryPhone   string `json:"primaryPhone"`
	SecondaryPhone string `json:"secondaryPhone"`
	PhoneNumber    string `json:"phoneNumber"`
	Address        string `json:"address"`
	EmployeeID     string `json:"employeeId"`
	AadhaarNumber  string `json:"aadhaarNumber"`
	DisplayName    string `json:"displayName"`
	PhotoURL       string `json:"photoURL"`
}

func (t *userTools) create(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var args createUserArgs
	if err := request.BindArguments(&args); err != nil {
		return argumentFailure(err), nil
	}
	if err := t.authorizeOperator(ctx); err != nil {
		return toolFailure("user_create authorization", err), nil
	}
	user := models.UserProfile{
		EmailID: args.EmailID, UID: args.UID, FirstName: args.FirstName, MiddleName: args.MiddleName,
		LastName: args.LastName, AlternateEmail: args.AlternateEmail, PrimaryPhone: args.PrimaryPhone,
		SecondaryPhone: args.SecondaryPhone, PhoneNumber: args.PhoneNumber, Address: args.Address,
		EmployeeID: args.EmployeeID, AadhaarNumber: args.AadhaarNumber, Role: "employee",
		AccountStatus: "approved", DisplayName: args.DisplayName, PhotoURL: args.PhotoURL,
	}
	if err := t.users.Create(ctx, user); err != nil {
		return toolFailure("user_create", err), nil
	}
	created, err := t.users.Get(ctx, user.EmailID)
	if err != nil {
		return toolFailure("user_create follow-up read", err), nil
	}
	return jsonResult(created)
}

type updateUserArgs struct {
	EmailID        string  `json:"emailId"`
	FirstName      *string `json:"firstName"`
	MiddleName     *string `json:"middleName"`
	LastName       *string `json:"lastName"`
	AlternateEmail *string `json:"alternateEmail"`
	PrimaryPhone   *string `json:"primaryPhone"`
	SecondaryPhone *string `json:"secondaryPhone"`
	PhoneNumber    *string `json:"phoneNumber"`
	Address        *string `json:"address"`
	EmployeeID     *string `json:"employeeId"`
	AadhaarNumber  *string `json:"aadhaarNumber"`
	DisplayName    *string `json:"displayName"`
	PhotoURL       *string `json:"photoURL"`
}

func (t *userTools) update(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var args updateUserArgs
	if err := request.BindArguments(&args); err != nil {
		return argumentFailure(err), nil
	}
	if err := t.authorizeOperator(ctx); err != nil {
		return toolFailure("user_update authorization", err), nil
	}
	user, err := t.users.Get(ctx, args.EmailID)
	if err != nil {
		return toolFailure("user_update lookup", err), nil
	}
	applyString(&user.FirstName, args.FirstName)
	applyString(&user.MiddleName, args.MiddleName)
	applyString(&user.LastName, args.LastName)
	applyString(&user.AlternateEmail, args.AlternateEmail)
	applyString(&user.PrimaryPhone, args.PrimaryPhone)
	applyString(&user.SecondaryPhone, args.SecondaryPhone)
	applyString(&user.PhoneNumber, args.PhoneNumber)
	applyString(&user.Address, args.Address)
	applyString(&user.EmployeeID, args.EmployeeID)
	applyString(&user.AadhaarNumber, args.AadhaarNumber)
	applyString(&user.DisplayName, args.DisplayName)
	applyString(&user.PhotoURL, args.PhotoURL)
	if err := t.users.Update(ctx, user); err != nil {
		return toolFailure("user_update", err), nil
	}
	updated, err := t.users.Get(ctx, args.EmailID)
	if err != nil {
		return toolFailure("user_update follow-up read", err), nil
	}
	return jsonResult(updated)
}

func applyString(target *string, value *string) {
	if value != nil {
		*target = *value
	}
}

func (t *userTools) delete(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	emailID, err := request.RequireString("emailId")
	if err != nil {
		return argumentFailure(err), nil
	}
	confirm, err := request.RequireBool("confirm")
	if err != nil || !confirm {
		return argumentFailure(errors.New("confirm=true is required to delete a profile")), nil
	}
	if err := t.authorizeOperator(ctx); err != nil {
		return toolFailure("user_delete authorization", err), nil
	}
	if err := t.users.Delete(ctx, emailID); err != nil {
		return toolFailure("user_delete", err), nil
	}
	return jsonResult(map[string]any{"deleted": true, "emailId": emailID, "firebaseAuthAccountDeleted": false})
}

func (t *userTools) setRoles(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	emailID, err := request.RequireString("emailId")
	if err != nil {
		return argumentFailure(err), nil
	}
	roles, err := request.RequireStringSlice("roles")
	if err != nil {
		return argumentFailure(err), nil
	}
	if err := requireConfirmation(request, "confirm", "confirm=true is required to change access roles"); err != nil {
		return argumentFailure(err), nil
	}
	if err := t.authorizeOperator(ctx); err != nil {
		return toolFailure("user_set_roles authorization", err), nil
	}
	updated, err := t.users.SetRoles(ctx, t.operatorUID, emailID, roles)
	if err != nil {
		return toolFailure("user_set_roles", err), nil
	}
	return jsonResult(updated)
}

func (t *userTools) deactivate(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	employeeID, err := request.RequireString("employeeId")
	if err != nil {
		return argumentFailure(err), nil
	}
	if err := requireConfirmation(request, "confirm", "confirm=true is required to deactivate an employee"); err != nil {
		return argumentFailure(err), nil
	}
	if err := t.authorizeOperator(ctx); err != nil {
		return toolFailure("employee_deactivate authorization", err), nil
	}
	user, err := t.users.DeactivateByEmployeeID(ctx, employeeID, t.operatorUID)
	if err != nil {
		return toolFailure("employee_deactivate", err), nil
	}
	return jsonResult(user)
}

func (t *userTools) activate(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	employeeID, err := request.RequireString("employeeId")
	if err != nil {
		return argumentFailure(err), nil
	}
	if err := requireConfirmation(request, "confirm", "confirm=true is required to reactivate an employee"); err != nil {
		return argumentFailure(err), nil
	}
	if err := t.authorizeOperator(ctx); err != nil {
		return toolFailure("employee_activate authorization", err), nil
	}
	user, err := t.users.ActivateByEmployeeID(ctx, employeeID)
	if err != nil {
		return toolFailure("employee_activate", err), nil
	}
	return jsonResult(user)
}

func (t *userTools) bulkUpload(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	csvText, err := request.RequireString("csv")
	if err != nil {
		return argumentFailure(err), nil
	}
	if int64(len(csvText)) > t.maxCSVBytes {
		return argumentFailure(fmt.Errorf("CSV content exceeds the configured %d-byte limit", t.maxCSVBytes)), nil
	}
	if err := requireConfirmation(request, "confirm", "confirm=true is required for bulk profile upsert"); err != nil {
		return argumentFailure(err), nil
	}
	if err := t.authorizeOperator(ctx); err != nil {
		return toolFailure("users_bulk_upload_csv authorization", err), nil
	}
	result, err := t.users.BulkUpload(ctx, strings.NewReader(csvText), t.maxCSVRows)
	if err != nil {
		return toolFailure("users_bulk_upload_csv", err), nil
	}
	return jsonResult(result)
}

func requireConfirmation(request mcp.CallToolRequest, key, message string) error {
	confirmed, err := request.RequireBool(key)
	if err != nil {
		return err
	}
	if !confirmed {
		return errors.New(message)
	}
	return nil
}

func (t *userTools) authorizeOperator(ctx context.Context) error {
	if !t.allowMutations || t.operatorUID == "" {
		return errors.New("MCP mutations are not enabled or no operator UID is configured")
	}
	operator, err := t.users.GetByUID(ctx, t.operatorUID)
	if err != nil {
		return fmt.Errorf("load configured MCP operator: %w", err)
	}
	if operator.AccountStatus == "pending" || operator.AccountStatus == "rejected" || operator.EmploymentStatus == "deactivated" {
		return errors.New("configured MCP operator is not an approved active account")
	}
	for _, role := range append([]string{operator.Role}, operator.Roles...) {
		for _, value := range strings.Split(role, ",") {
			if strings.EqualFold(strings.TrimSpace(value), "admin") {
				return nil
			}
		}
	}
	return errors.New("configured MCP operator does not have the admin role")
}

func jsonResult(value any) (*mcp.CallToolResult, error) {
	result, err := mcp.NewToolResultJSON(value)
	if err != nil {
		return nil, fmt.Errorf("encode MCP tool result: %w", err)
	}
	return result, nil
}

func argumentFailure(err error) *mcp.CallToolResult {
	return mcp.NewToolResultError(err.Error())
}

func toolFailure(operation string, err error) *mcp.CallToolResult {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return mcp.NewToolResultError(err.Error())
	case errors.Is(err, store.ErrConflict), errors.Is(err, service.ErrConflict):
		return mcp.NewToolResultError(err.Error())
	case errors.Is(err, service.ErrValidation):
		return mcp.NewToolResultError(err.Error())
	case errors.Is(err, service.ErrPartialMutation):
		return mcp.NewToolResultError("Partial update: PostgreSQL profile, Firestore access metadata, and Firebase Auth state may differ; verify the employee state before retrying.")
	default:
		logging.Errorf("MCP tool %s failed (%T)", operation, err)
		return mcp.NewToolResultError("The operation failed; inspect MCP server logs for the operation name.")
	}
}
