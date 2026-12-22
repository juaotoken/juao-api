package middleware

import (
	"net/http"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// RejectSharedWalletMember 拦截共享钱包成员的充值、兑换码、套餐购买与邀请返利转余额：
// 一家公司的钱只能由付费主账号支付，便于对账。只拦下单入口，
// 绑定前已下单、绑定后才回调的订单仍正常入账（入主账号钱包）。
func RejectSharedWalletMember() gin.HandlerFunc {
	return func(c *gin.Context) {
		userId := c.GetInt("id")
		ownerId := model.WalletUserId(userId)
		if ownerId == userId {
			c.Next()
			return
		}
		ownerName, _ := model.GetUsernameById(ownerId, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "你的账号使用主账号 " + ownerName + " 的共享钱包，不能自行充值、购买套餐或转入邀请返利，请联系主账号充值",
		})
		c.Abort()
	}
}
