package api

type accountResponse struct {
	AccountID   string   `json:"account_id"`
	DisplayName string   `json:"display_name"`
	Tier        string   `json:"tier"`
	Status      string   `json:"status"`
	Bindings    []string `json:"bindings"`
}

type subscriptionResponse struct {
	Tier             string `json:"tier"`
	Status           string `json:"status"`
	AutoRenew        bool   `json:"auto_renew"`
	CurrentPeriodEnd string `json:"current_period_end"`
}

type runtimeResponse struct {
	BindingType string `json:"binding_type"`
	Status      string `json:"status"`
}

type preferencesResponse struct {
	ModelPreference      string `json:"model_preference"`
	ResponseStyle        string `json:"response_style"`
	Language             string `json:"language"`
	WebToolEnabled       bool   `json:"web_tool_enabled"`
	ToolConfirmationMode string `json:"tool_confirmation_mode"`
}

type staticState struct {
	account      accountResponse
	subscription subscriptionResponse
	runtime      runtimeResponse
	preferences  preferencesResponse
}

func defaultState() *staticState {
	return &staticState{
		account: accountResponse{
			AccountID:   "demo-account",
			DisplayName: "Demo User",
			Tier:        "trial",
			Status:      "active",
			Bindings:    []string{"miniprogram"},
		},
		subscription: subscriptionResponse{
			Tier:             "trial",
			Status:           "active",
			AutoRenew:        false,
			CurrentPeriodEnd: "",
		},
		runtime: runtimeResponse{
			BindingType: "miniprogram",
			Status:      "none",
		},
		preferences: preferencesResponse{
			ModelPreference:      "balanced",
			ResponseStyle:        "concise",
			Language:             "zh-CN",
			WebToolEnabled:       true,
			ToolConfirmationMode: "smart",
		},
	}
}
