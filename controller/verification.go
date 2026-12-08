package controller

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/verification"

	"github.com/gin-gonic/gin"
)

// GetVerificationChallenge issues a human-check challenge for one scene. It is a
// public endpoint: the sign-in page asks for it before the user submits.
func GetVerificationChallenge(c *gin.Context) {
	scene := strings.ToLower(strings.TrimSpace(c.Query("scene")))
	if scene == "" {
		scene = verification.SceneLogin
	}
	challenge, err := verification.ChallengeForScene(scene)
	if err != nil {
		common.SysError(common.LogText("failed to issue verification challenge: %s", err.Error()))
		common.ApiErrorT(c, "Verification is temporarily unavailable, please try again")
		return
	}
	common.ApiSuccess(c, gin.H{
		"required":  challenge != nil,
		"challenge": challenge,
	})
}

// GetVerificationSettings returns the human-check configuration.
func GetVerificationSettings(c *gin.Context) {
	common.ApiSuccess(c, gin.H{
		"enabled":          verification.Enabled(),
		"mode":             verification.Mode(),
		"scenes":           verification.Scenes(),
		"pow_difficulty":   verification.DifficultyOrDefault(),
		"available_modes":  []string{verification.ModeImage, verification.ModeSlider, verification.ModePow},
		"available_scenes": []string{verification.SceneLogin, verification.SceneRegister, verification.SceneReset, verification.SceneSensitive},
	})
}

// UpdateVerificationSettings stores the human-check configuration.
func UpdateVerificationSettings(c *gin.Context) {
	var request struct {
		Enabled *bool    `json:"enabled"`
		Mode    *string  `json:"mode"`
		Scenes  []string `json:"scenes"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if request.Mode != nil {
		mode, ok := verification.NormalizeMode(*request.Mode)
		if !ok {
			common.ApiErrorT(c, "Unknown verification mode")
			return
		}
		if err := model.UpdateOption(verification.OptionMode, mode); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	if request.Scenes != nil {
		if err := model.UpdateOption(verification.OptionScenes, verification.SerializeScenes(request.Scenes)); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	if request.Enabled != nil {
		stored := "false"
		if *request.Enabled {
			stored = "true"
		}
		if err := model.UpdateOption(verification.OptionEnabled, stored); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	GetVerificationSettings(c)
}
