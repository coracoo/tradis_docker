package api

// Public Full/Community: configuration and harmless connectivity probes only.
import (
	"dockerpanel/backend/pkg/aihttp"
	"dockerpanel/backend/pkg/settings"
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"
)

func savedAIConnectionError(c *gin.Context, err error) {
	code, message := http.StatusServiceUnavailable, "模型连接暂时无法读取，请重试"
	if errors.Is(err, settings.ErrAIConnectionConflict) {
		code, message = 409, err.Error()
	}
	if errors.Is(err, settings.ErrAIConnectionInvalid) || errors.Is(err, settings.ErrAIKeyScopeMismatch) {
		code, message = 400, err.Error()
	}
	if errors.Is(err, settings.ErrAIConnectionUnavailable) || errors.Is(err, settings.ErrAIConnectionDefault) {
		code, message = 409, err.Error()
	}
	c.JSON(code, gin.H{"error": message})
}
func listSavedAIConnections(c *gin.Context) {
	value, err := settings.ListSavedAIConnections(c.Request.Context())
	if err != nil {
		savedAIConnectionError(c, err)
		return
	}
	c.JSON(200, value)
}
func saveSavedAIConnection(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16384)
	var input settings.SavedAIConnectionUpdate
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(400, gin.H{"error": "连接配置无效"})
		return
	}
	value, err := settings.SaveSavedAIConnection(c.Request.Context(), input)
	if err != nil {
		savedAIConnectionError(c, err)
		return
	}
	c.JSON(200, value)
}
func changeSavedAIConnection(c *gin.Context) {
	var input struct {
		ExpectedRevision string `json:"expectedRevision"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(400, gin.H{"error": "连接配置无效"})
		return
	}
	value, err := settings.ChangeSavedAIConnection(c.Request.Context(), c.Param("connection"), input.ExpectedRevision, c.Request.Method == http.MethodDelete)
	if err != nil {
		savedAIConnectionError(c, err)
		return
	}
	c.JSON(200, value)
}
func testSavedAIConnection(c *gin.Context) {
	ctx := c.Request.Context()
	s, key, record, err := settings.ResolveSavedAIConnection(ctx, c.Param("connection"), false)
	if err != nil {
		savedAIConnectionError(c, err)
		return
	}
	if s.AiModel == "" {
		c.JSON(400, gin.H{"error": "请先选择模型并保存"})
		return
	}
	result := runAIDiagnostic(ctx, aiDiagnosticConfig{BaseURL: s.AiBaseUrl, APIKey: key, Model: s.AiModel, Protocol: settings.EffectiveAIProtocol(s), Temperature: s.AiTemperature, ProbeTools: true}, nil, nil)
	if err = settings.VerifySavedAIConnection(ctx, record.ID, record.Revision, result.Inference.Verified, result.ToolRoundTrip.Verified); err != nil {
		savedAIConnectionError(c, err)
		return
	}
	c.JSON(200, result)
}
func listSavedAIConnectionModels(c *gin.Context) {
	ctx := c.Request.Context()
	s, key, _, err := settings.ResolveSavedAIConnection(ctx, c.Param("connection"), false)
	if err != nil {
		savedAIConnectionError(c, err)
		return
	}
	result, err := aihttp.New(aihttp.DiagnosticPolicy()).WithProtocol(s.AiProtocol).Models(ctx, s.AiBaseUrl, key)
	if err != nil {
		respondAIModelsError(c, err)
		return
	}
	metadata := settings.ParseAIProviderModelMetadata(result.Body)
	if err = settings.SaveAIProviderModelMetadata(ctx, s.AiBaseUrl, s.AiProtocol, metadata); err != nil {
		c.JSON(500, gin.H{"error": "模型列表保存失败"})
		return
	}
	c.JSON(200, gin.H{"models": parseAIModelIDs(result.Body), "metadata": metadata})
}
func getAIBehaviorDefaults(c *gin.Context) {
	c.JSON(200, settings.DefaultAIBehaviorSettings())
}

func readDraftAIConnection(c *gin.Context) (settings.Settings, string, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16384)
	var input settings.SavedAIConnectionUpdate
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(400, gin.H{"error": "连接配置无效"})
		return settings.Settings{}, "", false
	}
	configured, key, err := settings.ResolveSavedAIConnectionDraft(c.Request.Context(), input)
	if err != nil {
		savedAIConnectionError(c, err)
		return settings.Settings{}, "", false
	}
	return configured, key, true
}

func testDraftAIConnection(c *gin.Context) {
	s, key, ok := readDraftAIConnection(c)
	if !ok {
		return
	}
	if s.AiModel == "" {
		c.JSON(400, gin.H{"error": "请选择要测试的模型"})
		return
	}
	result := runAIDiagnostic(c.Request.Context(), aiDiagnosticConfig{BaseURL: s.AiBaseUrl, APIKey: key, Model: s.AiModel, Protocol: s.AiProtocol, Temperature: s.AiTemperature, ProbeTools: true}, nil, nil)
	c.JSON(200, result)
}

func listDraftAIConnectionModels(c *gin.Context) {
	s, key, ok := readDraftAIConnection(c)
	if !ok {
		return
	}
	result, err := aihttp.New(aihttp.DiagnosticPolicy()).WithProtocol(s.AiProtocol).Models(c.Request.Context(), s.AiBaseUrl, key)
	if err != nil {
		respondAIModelsError(c, err)
		return
	}
	c.JSON(200, gin.H{"models": parseAIModelIDs(result.Body), "metadata": settings.ParseAIProviderModelMetadata(result.Body)})
}
