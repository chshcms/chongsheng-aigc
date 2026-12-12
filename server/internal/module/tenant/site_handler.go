package tenant

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

type siteUpdateRequest struct {
	Name          *string `json:"name"`
	Title         *string `json:"title"`
	Logo          *string `json:"logo"`
	Description   *string `json:"description"`
	ThemeColor    *string `json:"themeColor"`
	ICPFiling     *string `json:"icpFiling"`
	PoliceFiling  *string `json:"policeFiling"`
	Announcement  *string `json:"announcement"`
	AllowRegister *bool   `json:"allowRegister"`
	AllowGuest    *bool   `json:"allowGuest"`
	// ShowUnreadBadge 顶部导航消息是否展示未读数。
	ShowUnreadBadge *bool               `json:"showUnreadBadge"`
	Agreements      *[]agreementRequest `json:"agreements"`
	FAQs            *[]faqRequest       `json:"faqs"`
	Support         *supportRequest     `json:"support"`
}

// supportRequest 客服信息入参。
type supportRequest struct {
	Phone    string `json:"phone"`
	Email    string `json:"email"`
	Wechat   string `json:"wechat"`
	WeChatQr string `json:"wechatQr"`
	QQ       string `json:"qq"`
	WorkTime string `json:"workTime"`
}

// faqRequest 常见问题配置项入参。
type faqRequest struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// agreementRequest 协议配置项入参。
type agreementRequest struct {
	Key     string `json:"key"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

func (r siteUpdateRequest) toInput() SiteInput {
	in := SiteInput{
		Name: r.Name, Title: r.Title, Logo: r.Logo, Description: r.Description,
		ThemeColor: r.ThemeColor, ICPFiling: r.ICPFiling, PoliceFiling: r.PoliceFiling, Announcement: r.Announcement,
		AllowRegister: r.AllowRegister, AllowGuest: r.AllowGuest,
		ShowUnreadBadge: r.ShowUnreadBadge,
	}
	if r.Agreements != nil {
		list := make([]Agreement, 0, len(*r.Agreements))
		for _, item := range *r.Agreements {
			list = append(list, Agreement{Key: item.Key, Title: item.Title, Content: item.Content})
		}
		in.Agreements = &list
	}
	if r.FAQs != nil {
		list := make([]SiteFAQ, 0, len(*r.FAQs))
		for _, item := range *r.FAQs {
			list = append(list, SiteFAQ{Question: item.Question, Answer: item.Answer})
		}
		in.FAQs = &list
	}
	if r.Support != nil {
		in.Support = &SiteSupport{
			Phone:    r.Support.Phone,
			Email:    r.Support.Email,
			Wechat:   r.Support.Wechat,
			WeChatQr: r.Support.WeChatQr,
			QQ:       r.Support.QQ,
			WorkTime: r.Support.WorkTime,
		}
	}
	return in
}

// registrationRequest 注册方式与消息发送配置入参。
type registrationRequest struct {
	RegisterType  string `json:"registerType"`
	AllowRegister *bool  `json:"allowRegister"`
	SMS           struct {
		Enabled         bool   `json:"enabled"`
		Provider        string `json:"provider"`
		AccessKeyID     string `json:"accessKeyId"`
		AccessKeySecret string `json:"accessKeySecret"`
		Region          string `json:"region"`
		SignName        string `json:"signName"`
		TemplateCode    string `json:"templateCode"`
	} `json:"sms"`
	Mail struct {
		Enabled     bool   `json:"enabled"`
		Host        string `json:"host"`
		Port        int    `json:"port"`
		Encryption  string `json:"encryption"`
		Username    string `json:"username"`
		Password    string `json:"password"`
		FromName    string `json:"fromName"`
		FromAddress string `json:"fromAddress"`
	} `json:"mail"`
}

func (r registrationRequest) toInput() RegistrationConfigInput {
	return RegistrationConfigInput{
		RegisterType:  r.RegisterType,
		AllowRegister: r.AllowRegister,
		SMS: SMSSaveInput{
			Enabled: r.SMS.Enabled, Provider: r.SMS.Provider, AccessKeyID: r.SMS.AccessKeyID,
			AccessKeySecret: r.SMS.AccessKeySecret, Region: r.SMS.Region,
			SignName: r.SMS.SignName, TemplateCode: r.SMS.TemplateCode,
		},
		Mail: MailSaveInput{
			Enabled: r.Mail.Enabled, Host: r.Mail.Host, Port: r.Mail.Port,
			Encryption: r.Mail.Encryption, Username: r.Mail.Username, Password: r.Mail.Password,
			FromName: r.Mail.FromName, FromAddress: r.Mail.FromAddress,
		},
	}
}

type domainRequest struct {
	Domain  string `json:"domain"`
	Type    string `json:"type"`
	Primary bool   `json:"primary"`
	Remark  string `json:"remark"`
	Verify  *bool  `json:"verified"`
}

// PublicSite 站点前台公开信息：由 Host / X-Site-Code 解析站点。
func (h *Handler) PublicSite(c *gin.Context) {
	view, err := h.svc.Site(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// GetSite 当前站点资料（运营端）。
func (h *Handler) GetSite(c *gin.Context) {
	view, err := h.svc.Site(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// UpdateSite 更新当前站点资料（运营端）。
func (h *Handler) UpdateSite(c *gin.Context) {
	var req siteUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	tc := core.TenantFrom(c.Request.Context())
	if tc == nil {
		core.Fail(c, core.TenantRequired())
		return
	}
	view, err := h.svc.UpdateSite(c.Request.Context(), tc.ID, req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// GetRegistration 当前站点注册方式与消息发送配置。
func (h *Handler) GetRegistration(c *gin.Context) {
	view, err := h.svc.RegistrationConfig(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SaveRegistration 保存当前站点注册方式与消息发送配置。
func (h *Handler) SaveRegistration(c *gin.Context) {
	var req registrationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveRegistrationConfig(c.Request.Context(), req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// storageSaveRequest 附件存储配置保存入参。密钥留空表示保留已保存的值。
type storageSaveRequest struct {
	Driver        string `json:"driver"`
	Endpoint      string `json:"endpoint"`
	Region        string `json:"region"`
	Bucket        string `json:"bucket"`
	AccessKey     string `json:"accessKey"`
	SecretKey     string `json:"secretKey"`
	UseSSL        bool   `json:"useSSL"`
	PublicBaseURL string `json:"publicBaseURL"`
	FTPHost       string `json:"ftpHost"`
	FTPPort       int    `json:"ftpPort"`
	FTPUser       string `json:"ftpUser"`
	FTPPass       string `json:"ftpPass"`
	FTPPrefix     string `json:"ftpPrefix"`
}

func (r storageSaveRequest) toInput() StorageConfigInput {
	return StorageConfigInput{
		Driver: r.Driver, Endpoint: r.Endpoint, Region: r.Region, Bucket: r.Bucket,
		AccessKey: r.AccessKey, SecretKey: r.SecretKey, UseSSL: r.UseSSL, PublicBaseURL: r.PublicBaseURL,
		FTPHost: r.FTPHost, FTPPort: r.FTPPort, FTPUser: r.FTPUser, FTPPass: r.FTPPass, FTPPrefix: r.FTPPrefix,
	}
}

// GetStorageConfig 当前站点附件存储配置（运营端）。
// GetWatermark 读取当前站点 AI 合规水印配置（运营端）。
func (h *Handler) GetWatermark(c *gin.Context) {
	view, err := h.svc.GetWatermark(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SaveWatermark 保存当前站点 AI 合规水印配置（运营端）。
func (h *Handler) SaveWatermark(c *gin.Context) {
	var req WatermarkInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	view, err := h.svc.UpdateWatermark(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) GetStorageConfig(c *gin.Context) {
	view, err := h.svc.StorageConfig(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SaveStorageConfig 保存当前站点附件存储配置（运营端）。
func (h *Handler) SaveStorageConfig(c *gin.Context) {
	var req storageSaveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveStorageConfig(c.Request.Context(), req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// GetPlatformStorageConfig 读取平台自身附件存储配置（总后台）。
func (h *Handler) GetPlatformStorageConfig(c *gin.Context) {
	view, err := h.svc.PlatformStorageConfig(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SavePlatformStorageConfig 保存平台自身附件存储配置（总后台）。
func (h *Handler) SavePlatformStorageConfig(c *gin.Context) {
	var req storageSaveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SavePlatformStorageConfig(c.Request.Context(), req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// PlatformGetSite 平台查看指定站点资料。
func (h *Handler) PlatformGetSite(c *gin.Context) {
	view, err := h.svc.GetSite(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// PlatformUpdateSite 平台更新指定站点资料。
func (h *Handler) PlatformUpdateSite(c *gin.Context) {
	var req siteUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.UpdateSite(c.Request.Context(), c.Param("id"), req.toInput())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// ListDomains 当前站点域名（运营端）。
func (h *Handler) ListDomains(c *gin.Context) {
	rows, err := h.svc.ListDomains(c.Request.Context(), "")
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, rows)
}

// PlatformListDomains 平台查看站点域名。
func (h *Handler) PlatformListDomains(c *gin.Context) {
	rows, err := h.svc.ListDomains(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, rows)
}

// PlatformAddDomain 平台为站点绑定域名。
func (h *Handler) PlatformAddDomain(c *gin.Context) {
	var req domainRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	row, err := h.svc.AddDomain(c.Request.Context(), c.Param("id"), DomainInput{
		Domain: req.Domain, Type: req.Type, Primary: req.Primary, Remark: req.Remark,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, row)
}

// PlatformUpdateDomain 平台更新域名（主域名 / 验证状态）。
func (h *Handler) PlatformUpdateDomain(c *gin.Context) {
	var req domainRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	row, err := h.svc.UpdateDomain(c.Request.Context(), c.Param("id"), DomainInput{
		Type: req.Type, Primary: req.Primary, Remark: req.Remark, Verify: req.Verify,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, row)
}

// PlatformDeleteDomain 平台解绑域名。
func (h *Handler) PlatformDeleteDomain(c *gin.Context) {
	if err := h.svc.DeleteDomain(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}
