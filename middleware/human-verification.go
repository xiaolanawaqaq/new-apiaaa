package middleware

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service/verification"

	"github.com/gin-gonic/gin"
)

// 请求头携带验证码的答案，这样登录表单的 JSON 结构不用变，客户端也不用感知。
const (
	verificationIdHeader     = "X-Verification-Id"
	verificationAnswerHeader = "X-Verification-Answer"
)

// HumanVerification guards one scene with the self-hosted check. It is a no-op
// while the feature is off, which is how the deployment ships.
func HumanVerification(scene string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !verification.SceneEnabled(scene) {
			c.Next()
			return
		}
		id := c.GetHeader(verificationIdHeader)
		answer := c.GetHeader(verificationAnswerHeader)
		if err := verification.VerifyRequestAnswer(scene, id, answer); err != nil {
			message := "Verification failed, please refresh the page and try again"
			if err == verification.ErrChallengeWrong {
				message = "Verification answer is incorrect, please try again"
			}
			common.ApiErrorT(c, message)
			c.Abort()
			return
		}
		c.Next()
	}
}
