<template>
  <ResourceWorkbench class="settings-workbench">
    <template #toolbar>
      <div class="toolbar workbench-toolbar settings-toolbar">
        <div class="toolbar-left workbench-toolbar-left">
          <SearchInput v-model="settingsSearchQuery" placeholder="搜索设置名称、功能或配置项..." />
          <SegmentedTabs
            class="settings-category-tabs"
            data-tour="settings-categories"
            :model-value="activeSettingCategory"
            :options="settingCategoryTabs"
            aria-label="设置分类"
            panel-id="settings-tab-panel"
            @update:model-value="selectSettingCategory"
          />
        </div>
        <div class="toolbar-right">
          <button class="secondary-btn" :disabled="!cardLayout?.ready" @click="cardLayout?.reset()">恢复默认布局</button>
          <button class="secondary-btn" :disabled="accountBusy" @click="refreshSettingsPage">
            <DynamicIcon name="refresh" :size="16" />
            刷新
          </button>
        </div>
      </div>
    </template>

    <div id="settings-tab-panel" ref="settingsPageRef" class="settings-page" role="tabpanel" aria-label="系统设置">
    <div v-if="visibleSettingSections.size === 0" class="settings-empty">
      <DynamicIcon name="search" :size="24" />
      <strong>没有匹配的设置</strong>
      <span>尝试搜索设置名称、功能或配置项</span>
    </div>
    <!-- 当前分类设置 -->
    <SettingsCardLayout v-else ref="cardLayout" :sections="settingSections">
        <!-- 外观设置 -->
        <div id="appearance-settings" v-if="isSettingSectionVisible('appearance')" class="settings-card" data-setting-key="appearance">
          <div class="card-header">
            <h3 class="card-title">
              <DynamicIcon name="palette" :size="18" class="card-icon" />
              外观设置
            </h3>
          </div>
          <div class="card-body">
            <div class="form-group">
              <label class="form-label" for="appearance-theme">主题配色</label>
              <div class="color-theme-selector">
                <select id="appearance-theme" class="form-input" :value="currentTheme" @change="setTheme($event.target.value)">
                  <option v-for="theme in colorThemes" :key="theme.id" :value="theme.id">{{ theme.name }}</option>
                </select>
                <div class="theme-layer-preview" aria-label="当前主题的界面层级">
                  <span class="theme-layer theme-layer--header">顶部</span>
                  <span class="theme-layer theme-layer--sidebar">侧栏</span>
                  <span class="theme-layer theme-layer--panel">内容</span>
                  <span class="theme-layer theme-layer--action">操作</span>
                </div>
              </div>
              <p class="form-hint">统一调整顶部、侧栏、内容层级与操作配色，支持浅色和暗色模式。</p>
            </div>
            <div class="form-group">
              <SwitchToggle :model-value="isDark" label="暗色模式" @update:model-value="toggleDarkMode" />
              <p class="form-hint">切换亮色/暗色主题</p>
            </div>
            <div class="form-group">
              <label class="form-label">图标风格</label>
              <div class="icon-set-selector">
                <button
                  v-ripple
                  v-for="set in iconSets" 
                  :key="set.id"
                  class="icon-set-btn"
                  :class="{ active: iconStore.iconSet === set.id }"
                  @click="setIconSet(set.id)"
                >
                  <span class="icon-preview">
                    <IconLucideBox v-if="set.id === 'lucide'" class="w-5 h-5" />
                    <IconTablerBox v-else class="w-5 h-5" />
                  </span>
                  <span class="icon-set-name">{{ set.name }}</span>
                </button>
              </div>
              <p class="form-hint">选择界面图标风格（Lucide 或 Tabler）</p>
            </div>
          </div>
        </div>

        <div id="reference-settings" v-if="isSettingSectionVisible('references')" class="settings-card" data-setting-key="references">
          <div class="card-header"><h3 class="card-title"><DynamicIcon name="book-open" :size="18" class="card-icon" />参考资料</h3></div>
          <div class="card-body reference-links">
            <a href="/assets/app-icons/ATTRIBUTION.html" target="_blank" rel="noopener noreferrer"><span><strong>第三方应用图标说明</strong><small>查看随附图标的来源与许可</small></span><DynamicIcon name="external-link" :size="16" /></a>
            <a href="https://lucide.dev/" target="_blank" rel="noopener noreferrer"><span><strong>Lucide</strong><small>界面图标与使用文档</small></span><DynamicIcon name="external-link" :size="16" /></a>
            <a href="https://tabler.io/icons" target="_blank" rel="noopener noreferrer"><span><strong>Tabler Icons</strong><small>界面图标与使用文档</small></span><DynamicIcon name="external-link" :size="16" /></a>
            <a href="https://github.com/material-foundation/material-color-utilities" target="_blank" rel="noopener noreferrer"><span><strong>Material Color Utilities</strong><small>主题配色规范与工具</small></span><DynamicIcon name="external-link" :size="16" /></a>
          </div>
        </div>

        <!-- 安全设置 -->
        <div id="security-settings" v-if="isSettingSectionVisible('security')" class="settings-card" data-setting-key="security">
          <div class="card-header">
            <h3 class="card-title">
              <DynamicIcon name="shield" :size="18" class="card-icon" />
              安全设置
            </h3>
          </div>
          <div class="card-body">
            <form class="form-group" data-account-form="username" @submit.prevent="updateUsername">
              <label class="form-label" for="admin-new-username">修改管理员账号</label>
              <p v-if="currentUsername" class="form-hint">当前账号：{{ currentUsername }}</p>
              <p v-else-if="currentUserLoading" class="form-hint">正在加载当前账号...</p>
              <p v-else-if="currentUserError" class="form-hint">
                当前账号加载失败。
                <ActionButton data-account-retry @click="loadCurrentUser">重试</ActionButton>
              </p>
              <input id="admin-new-username" v-model="usernameForm.newUsername" type="text" autocomplete="username" class="form-input" placeholder="新管理员账号" :disabled="!currentUsername || accountBusy" />
              <input v-model="usernameForm.currentPassword" type="password" autocomplete="current-password" aria-label="修改账号的当前密码" class="form-input mt-2" placeholder="输入当前密码确认" :disabled="!currentUsername || accountBusy" />
              <p class="form-hint">账号为 1–64 个字符，支持中文，不能包含空白或控制字符。修改后密码不变，其他已登录会话需要重新登录。</p>
              <div class="form-actions">
                <button v-ripple type="submit" class="btn btn-primary" :class="{ 'is-loading': usernameLoading }" :disabled="!currentUsername || accountBusy">
                  <span v-if="usernameLoading" class="btn-spinner"></span>
                  更新账号
                </button>
              </div>
            </form>
            <div class="form-group" data-account-form="password">
              <label class="form-label">修改管理员密码</label>
              <input v-model="passwordForm.oldPassword" type="password" class="form-input" placeholder="当前密码" />
              <input v-model="passwordForm.newPassword" type="password" class="form-input mt-2" placeholder="新密码" />
              <input v-model="passwordForm.confirmPassword" type="password" class="form-input mt-2" placeholder="确认新密码" />
              <div class="form-actions">
                <button v-ripple class="btn btn-primary" :class="{ 'is-loading': passwordLoading }" :disabled="accountBusy" @click="updatePassword">
                  <span v-if="passwordLoading" class="btn-spinner"></span>
                  更新密码
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- 新手引导 -->
        <div id="onboarding-settings" v-if="isSettingSectionVisible('onboarding')" class="settings-card" data-setting-key="onboarding">
          <div class="card-header">
            <h3 class="card-title">
              <DynamicIcon name="compass" :size="18" class="card-icon" />
              新手引导
            </h3>
          </div>
          <div class="card-body">
            <div class="form-group">
              <SwitchToggle
                :model-value="onboarding.showEntryBanner"
                label="显示新手引导横幅"
                @update:model-value="onToggleOnboardingBanner"
              />
              <p class="setting-hint">关闭后横幅不再出现；想再看可在此重新打开，或随时在仪表盘点「新手引导」。</p>
            </div>
          </div>
        </div>

        <div v-if="isSettingSectionVisible('sidebar')" id="sidebar-settings" class="settings-card" data-setting-key="sidebar">
          <div class="card-header">
            <h3 class="card-title"><DynamicIcon name="sidebar" :size="18" class="card-icon" />侧边栏</h3>
          </div>
          <div class="card-body"><SidebarVisibilitySettings /></div>
        </div>

        <!-- 高级选项 -->
        <div
          v-if="isSettingSectionVisible('advanced')"
          id="advanced-settings"
          class="settings-card"
          data-setting-key="advanced"
        >
          <div class="card-header">
            <h3 class="card-title">
              <DynamicIcon name="settings" :size="18" class="card-icon" />
              高级选项
            </h3>
          </div>
          <div class="card-body">
            <div class="form-group">
              <SwitchToggle
                :model-value="settingsForm.advancedMode"
                :disabled="advancedModeLoading"
                label="启用高级模式"
                @update:model-value="saveAdvancedMode"
              />
              <p class="form-hint">开启后将允许修改并保存高风险的 YAML 配置，建议仅在明确知道修改内容时使用。</p>
            </div>
          </div>
        </div>

        <!-- 系统诊断 -->
        <div
          v-if="isSettingSectionVisible('diagnostics')"
          id="diagnostics-settings"
          class="settings-card"
          data-setting-key="diagnostics"
        >
          <div class="card-header">
            <h3 class="card-title">
              <DynamicIcon name="download" :size="18" class="card-icon" />
              系统诊断
            </h3>
          </div>
          <div class="card-body">
            <div class="form-group">
              <p class="form-hint diagnostic-description">
                导出版本、Docker 运行信息、近期任务与系统事件，便于排查面板问题。
              </p>
              <p class="form-hint">诊断包不包含密钥、Token、项目配置或容器日志。</p>
              <div class="form-actions">
                <ActionButton
                  class="diagnostic-export-button"
                  :loading="diagnosticExporting"
                  @click="exportDiagnosticBundle"
                >
                  <DynamicIcon name="download" :size="16" />
                  导出诊断包
                </ActionButton>
              </div>
            </div>
          </div>
        </div>

        <!-- 服务配置 -->
        <div id="service-settings" v-if="isSettingSectionVisible('service')" class="settings-card" data-setting-key="service">
          <div class="card-header">
            <h3 class="card-title">
              <DynamicIcon name="server" :size="18" class="card-icon" />
              服务配置
            </h3>
          </div>
          <div class="card-body">
            <div class="form-group">
              <label class="form-label">内网服务器地址</label>
              <input v-model="settingsForm.lanUrl" class="form-input" placeholder="http://192.168.1.100" list="lan-address-candidates" />
              <datalist id="lan-address-candidates"><option v-for="address in lanAddresses" :key="address" :value="address" /></datalist>
              <p class="form-hint">用于自动生成内网访问的容器导航链接</p>
            </div>
            <div class="form-group">
              <label class="form-label">外网服务器地址</label>
              <input v-model="settingsForm.wanUrl" class="form-input" placeholder="https://example.com" />
              <p class="form-hint">用于自动生成外网访问的容器导航链接</p>
            </div>
            <EditionSettingsFields ref="fullServiceFieldsRef" v-model:fields="editionFields" section="service" />
            <div v-if="!isFullEdition" class="form-group">
              <label class="form-label">应用商店内容源</label>
              <input v-model="settingsForm.appStoreCDNURL" class="form-input" placeholder="https://github.com/coracoo/tradis_templates" />
              <p v-if="isGitHubTemplateSource" class="form-hint">GitHub 模板仓库</p>
              <p v-else class="form-hint">CDN 模板源</p>
            </div>
            <div class="form-group">
              <label class="form-label">镜像更新检查间隔（分钟）</label>
              <input v-model.number="settingsForm.imageUpdateIntervalMinutes" type="number" min="5" max="720" class="form-input" />
              <p class="form-hint">控制全局镜像更新检测的时间间隔，默认 120 分钟</p>
            </div>
            <div class="form-actions">
              <button v-ripple class="btn btn-primary" :class="{ 'is-loading': serverLoading }" :disabled="serverLoading" @click="saveServerSettings">
                <span v-if="serverLoading" class="btn-spinner"></span>
                保存配置
              </button>
            </div>
          </div>
        </div>

        <section id="volume-browser-settings" v-if="isSettingSectionVisible('volumeBrowser')" class="settings-card" data-setting-key="volumeBrowser">
          <div class="card-header"><h3 class="card-title"><DynamicIcon name="folder-open" :size="18" /> 卷文件浏览器</h3></div>
          <div class="card-body">
            <FormField label="浏览器类型" hint="新打开的会话使用所选浏览器；使用中的卷保持只读。Dufs 使用已下载的本机镜像。">
              <select id="volume-browser-provider" v-model="settingsForm.volumeBrowserProvider" class="form-input" :disabled="browserSettingsSaving"><option value="dufs">Dufs</option><option value="filebrowser">File Browser</option></select>
            </FormField>
            <div class="form-actions"><ActionButton type="primary" :loading="browserSettingsSaving" @click="saveBrowserSettings">保存浏览器配置</ActionButton></div>
          </div>
        </section>

        <section id="navigation-maintenance-settings" v-if="isSettingSectionVisible('navigationMaintenance')" class="settings-card" data-setting-key="navigationMaintenance">
          <div class="card-header"><h3 class="card-title"><DynamicIcon name="navigation" :size="18" /> 导航自动维护</h3></div>
          <div class="card-body">
            <FormField label="隐藏条目保留天数" hint="隐藏的自动导航保留指定天数后删除，默认 7 天。手工导航始终保留。">
              <input v-model.number="settingsForm.navigationHiddenRetentionDays" class="form-input" type="number" min="1" max="365" step="1" :disabled="navigationSettingsSaving" />
            </FormField>
            <div class="form-actions"><ActionButton type="primary" :loading="navigationSettingsSaving" @click="saveNavigationSettings">保存导航配置</ActionButton></div>
          </div>
        </section>

        <!-- NAS 部署默认值 -->
        <div
          v-if="isSettingSectionVisible('nasDefaults')"
          id="nas-defaults-settings"
          class="settings-card"
          data-setting-key="nasDefaults"
        >
          <div class="card-header">
            <h3 class="card-title">
              <DynamicIcon name="server-cog" :size="18" class="card-icon" />
              NAS 部署默认值
            </h3>
          </div>
          <div class="card-body">
            <div v-if="isFullEdition && deploymentPolicyTargets.length" class="form-group">
              <label class="form-label">配置对象</label>
              <select v-model="deploymentPolicyTarget" class="form-input" :disabled="deploymentPolicySaving || deploymentPolicyLoading" aria-label="部署默认值配置对象" @change="loadDeploymentPolicy">
                <option value="local">本机 Docker</option>
                <option v-for="target in deploymentPolicyTargets" :key="target.id" :value="target.id">{{ target.label }}</option>
              </select>
              <p v-if="deploymentPolicyTargetChannels.length" class="form-hint">连接方式：{{ deploymentPolicyTargetChannels.join(' · ') }}</p>
              <p class="form-hint">为所选设备和账号设置新应用的默认部署配置。</p>
            </div>
            <DeploymentDefaultsFields v-model="deploymentPolicyForm" :include-ports="deploymentPolicyTarget !== 'local'" :optional-identity="deploymentPolicyTarget !== 'local'" :disabled="deploymentPolicySaving || deploymentPolicyLoading || deploymentPolicyLoadedTarget !== deploymentPolicyTarget" />
            <div class="form-actions">
              <button type="button" class="btn btn-secondary" :disabled="deploymentPolicyLoading || deploymentPolicySaving" @click="loadDeploymentPolicy">重新读取</button>
              <button
                v-ripple
                class="btn btn-primary"
                :class="{ 'is-loading': deploymentPolicySaving }"
                :disabled="deploymentPolicyLoading || deploymentPolicySaving || deploymentPolicyLoadedTarget !== deploymentPolicyTarget || deploymentPolicyTarget !== 'local' && !deploymentPolicyMetadata.scope"
                @click="saveDeploymentPolicy"
              >
                <span v-if="deploymentPolicySaving" class="btn-spinner"></span>
                保存默认值
              </button>
            </div>
          </div>
        </div>

        <div
          v-if="isSettingSectionVisible('remoteNodes')"
          id="remote-management-settings"
          class="settings-card"
          data-setting-key="remoteNodes"
        >
          <RemoteNodesSettings :go-enabled="licenseStatus.tier === 'go'" />
        </div>

        <!-- AI 配置：复用设置页的独立卡片与双栏布局 -->
        <div v-if="isSettingSectionVisible('ai') || isSettingSectionVisible('aiModels')" id="ai-settings" class="settings-card" data-setting-key="ai">
          <div class="card-header"><h3 class="card-title"><DynamicIcon name="plug" :size="18" class="card-icon" />AI 连接</h3></div>
          <div class="card-body">
            <div class="form-group"><SwitchToggle v-model="settingsForm.aiEnabled" label="启用 AI 能力" :disabled="aiSaving" @update:model-value="saveAiEnabled" /></div>
            <SavedAIConnections @changed="aiConnectionsRevision++" />
          </div>
        </div>
        <div v-if="isFullEdition && isSettingSectionVisible('aiModels')" id="ai-models-settings" class="settings-card" data-setting-key="aiModels">
          <div class="card-header"><h3 class="card-title"><DynamicIcon name="cpu" :size="18" class="card-icon" />模型能力</h3></div>
          <div class="card-body"><EditionSettingsFields v-model:fields="editionFields" section="ai-models" :connections-revision="aiConnectionsRevision" /></div>
        </div>

        <div v-if="isFullEdition && isSettingSectionVisible('aiSearch')" id="ai-search-settings" class="settings-card" data-setting-key="aiSearch">
          <div class="card-header"><h3 class="card-title"><DynamicIcon name="search" :size="18" class="card-icon" />外部搜索</h3></div>
          <div class="card-body"><EditionSettingsFields v-model:fields="editionFields" section="ai-search" /></div>
        </div>

        <div v-if="isFullEdition && isSettingSectionVisible('gameTips')" id="game-tips-settings" class="settings-card" data-setting-key="gameTips">
          <div class="card-header"><h3 class="card-title"><DynamicIcon name="message-circle" :size="18" class="card-icon" />容器跑跑语聊</h3></div>
          <div class="card-body"><EditionSettingsFields v-model:fields="editionFields" section="game-tips" /></div>
        </div>

        <div v-if="isSettingSectionVisible('aiBehavior')" id="ai-behavior-settings" class="settings-card" data-setting-key="aiBehavior">
          <div class="card-header"><h3 class="card-title"><DynamicIcon name="edit" :size="18" class="card-icon" />行为与提示词</h3></div>
          <div class="card-body">
            <div class="form-group">
              <SwitchToggle v-model="settingsForm.aiAllowCreateCategory" label="允许 AI 创建导航分类" />
              <p class="form-hint">关闭后，AI 只能从现有分类候选中选择；开启后可创建简短、可复用的新分类</p>
            </div>
            <div class="form-group">
              <label class="form-label">导航识别提示词</label>
              <textarea v-model="settingsForm.aiNavigationPrompt" rows="4" class="form-textarea" placeholder="用于导航标题、分类、图标识别"></textarea>
              <p class="form-hint">场景：导航页重新识别、容器自动发现后的 AI 补全</p>
            </div>
            <div class="form-group">
              <label class="form-label">Compose 生成提示词</label>
              <textarea v-model="settingsForm.aiComposePrompt" rows="4" class="form-textarea" placeholder="用于 Compose YAML 和 .env 生成"></textarea>
              <p class="form-hint">{{ editionSettingsCopy.aiComposePromptHint }}</p>
            </div>
            <EditionSettingsFields v-if="isFullEdition" v-model:fields="editionFields" section="ai-behavior" />
            <div class="form-actions"><button v-ripple class="btn btn-primary" :class="{ 'is-loading': aiSaving }" :disabled="aiSaving" @click="saveAiSettings"><span v-if="aiSaving" class="btn-spinner"></span>保存行为与提示词</button><ActionButton :disabled="aiSaving" @click="resetAiBehavior">恢复默认</ActionButton></div>
          </div>
        </div>

        <div v-if="isSettingSectionVisible('agentAuthorization')" id="agent-authorization-settings" class="settings-card" data-setting-key="agentAuthorization">
          <div class="card-header"><h3 class="card-title"><DynamicIcon name="shield-check" :size="18" class="card-icon" />Agent 执行确认</h3></div>
          <div class="card-body">
            <EditionSettingsFields v-model:fields="editionFields" section="agent-authorization" />
          </div>
        </div>

        <LicenseSettingsPanel
          v-if="isSettingSectionVisible('license')"
          id="license-settings"
          class="settings-card"
          data-setting-key="license"
          :status="licenseStatus"
          @status-change="onLicenseStatusChange"
        />

        <NotificationPreferences
          v-if="isSettingSectionVisible('notifications')"
          ref="notificationPreferencesRef"
          id="notification-settings"
          data-setting-key="notifications"
        />

        <GitHubAppSettingsPanel
          v-if="licenseStatus.tier === 'go' && isSettingSectionVisible('github')"
          id="github-token-settings"
          class="settings-card"
          data-setting-key="github"
        />

        <!-- 端口管理设置 -->
        <div
          v-if="isSettingSectionVisible('ports')"
          id="port-settings"
          class="settings-card"
          data-setting-key="ports"
        >
          <div class="card-header">
            <h3 class="card-title">
              <DynamicIcon name="network" :size="18" class="card-icon" />
              自动部署默认端口范围
            </h3>
          </div>
          <div class="card-body">
            <div class="form-group">
              <label class="form-label">自动分配范围</label>
              <div class="range-inputs">
                <input v-model.number="allocSettings.start" type="number" min="1024" max="65535" class="form-input" placeholder="起始端口" />
                <span class="range-separator">-</span>
                <input v-model.number="allocSettings.end" type="number" min="1024" max="65535" class="form-input" placeholder="结束端口" />
              </div>
              <p class="form-hint">自动部署需要分配端口时，从此范围选择可用端口。</p>
            </div>
            <div class="form-group">
              <SwitchToggle v-model="allocSettings.allowAutoAllocPort" label="允许自动部署工具分配端口" />
              <p class="form-hint">开启后，自动部署可使用上述范围中的空闲端口。</p>
            </div>
            <div class="form-actions">
              <button v-ripple class="btn btn-primary" :class="{ 'is-loading': allocLoading }" :disabled="allocLoading" @click="saveAllocSettings">
                <span v-if="allocLoading" class="btn-spinner"></span>
                保存范围
              </button>
            </div>
          </div>
        </div>

        <!-- 卷备份 -->
        <div
          v-if="isSettingSectionVisible('backup')"
          id="volume-backup-settings"
          class="settings-card"
          data-setting-key="backup"
        >
          <div class="card-header">
            <h3 class="card-title">
              <DynamicIcon name="backup" :size="18" class="card-icon" />
              卷备份（docker-volume-backup）
            </h3>
          </div>
          <div class="card-body">
            <details class="setting-disclosure" data-settings-group="backup-local" open>
              <summary class="setting-disclosure__summary">
                <span><strong>基础与本地备份</strong><small>卷、归档目录与执行计划</small></span>
                <DynamicIcon name="chevron-down" :size="16" />
              </summary>
              <div class="setting-disclosure__body">
            <div class="form-group">
              <SwitchToggle v-model="settingsForm.volumeBackupEnabled" label="启用卷定时备份" />
              <p class="form-hint">启用后会创建并托管一个 offen/docker-volume-backup 容器，配置来自下方环境变量</p>
            </div>
            <div class="form-group">
              <label class="form-label">镜像</label>
              <input v-model="settingsForm.volumeBackupImage" class="form-input" placeholder="offen/docker-volume-backup:latest" />
            </div>
            <div class="form-group">
              <label class="form-label">选择需要备份的卷</label>
              <Multiselect
                v-model="settingsForm.volumeBackupVolumes"
                :options="volumeOptions"
                placeholder="选择需要备份的卷（可多选）"
              />
              <p class="form-hint">会以只读方式挂载到 /backup/&lt;volume&gt; 供 docker-volume-backup 备份</p>
            </div>
            <div class="form-group">
              <label class="form-label">本地归档目录（可选）</label>
              <input v-model="settingsForm.volumeBackupArchiveDir" class="form-input" placeholder="例如：/data/backups" />
              <p class="form-hint">配置后会将该宿主机绝对路径挂载到容器 /archive，用于保存本地备份副本；目录不存在时会自动创建</p>
              <div class="alert alert-warning">
                <DynamicIcon name="warning" :size="16" />
                请确认该路径位于 Docker 守护进程所在宿主机，且有足够磁盘空间
              </div>
            </div>
            <div class="form-group">
              <label class="form-label">每日备份（Cron 表达式）</label>
              <input v-model="settingsForm.volumeBackupCronExpression" class="form-input" placeholder="@daily" />
              <p class="form-hint">默认 @daily。更多配置参考：https://offen.github.io/docker-volume-backup/reference/</p>
            </div>
            <div class="form-group">
              <SwitchToggle v-model="settingsForm.volumeBackupMountDockerSock" label="挂载 Docker Socket" />
              <p class="form-hint">允许备份容器与 Docker 交互（例如 stop-during-backup）。禁用则不挂载 /var/run/docker.sock</p>
            </div>
              </div>
            </details>
            <details class="setting-disclosure" data-settings-group="backup-remote">
              <summary class="setting-disclosure__summary">
                <span><strong>远程存储</strong><small>S3、WebDAV 与高级环境变量</small></span>
                <DynamicIcon name="chevron-down" :size="16" />
              </summary>
              <div class="setting-disclosure__body">
            <div class="form-group">
              <label class="form-label">远程存储预设</label>
              <div class="inline-field">
                <select v-model="volumeBackupStoragePreset" class="form-input">
                  <option value="s3">S3 兼容存储</option>
                  <option value="webdav">WebDAV</option>
                </select>
                <button type="button" class="btn btn-secondary" @click="applyVolumeBackupStoragePreset">
                  写入模板
                </button>
              </div>
              <p class="form-hint">会把 S3/WebDAV 所需变量追加或更新到下方环境变量；保存后重建备份容器即可生效</p>
            </div>
            <div class="form-group">
              <label class="form-label">环境变量</label>
              <textarea v-model="settingsForm.volumeBackupEnv" rows="6" class="form-textarea" placeholder="留空表示不修改；重新输入会覆盖已保存配置。例如：&#10;BACKUP_CRON_EXPRESSION=0 3 * * *&#10;BACKUP_FILENAME=backup-%Y-%m-%dT%H-%M-%S.tar.gz&#10;AWS_S3_BUCKET_NAME=xxx"></textarea>
              <p v-if="settingsForm.volumeBackupEnvStored" class="form-hint">已加密保存。出于安全考虑不会回显，留空表示不修改。</p>
              <p v-else class="form-hint">仅支持 KEY=VALUE 格式；不会在界面日志中回显敏感值</p>
            </div>
              </div>
            </details>
            <div class="form-actions">
              <button v-ripple class="btn btn-primary" :class="{ 'is-loading': volumeBackupSaving }" :disabled="volumeBackupSaving" @click="saveVolumeBackupSettings">
                <span v-if="volumeBackupSaving" class="btn-spinner"></span>
                保存卷备份配置
              </button>
              <button
                v-ripple
                class="btn btn-warning" 
                :class="{ 'is-loading': volumeBackupRebuilding }"
                :disabled="!settingsForm.volumeBackupEnabled || volumeBackupRebuilding" 
                @click="rebuildVolumeBackup"
              >
                <span v-if="volumeBackupRebuilding" class="btn-spinner"></span>
                重建备份容器
              </button>
              <ActionButton @click="refreshVolumeOptions">刷新卷列表</ActionButton>
            </div>
          </div>
        </div>

    </SettingsCardLayout>
    </div>
  </ResourceWorkbench>

</template>

<script setup>
import { storeToRefs } from 'pinia'
import { ref, computed, nextTick, onMounted, onBeforeUnmount, watch } from 'vue'
import SettingsCardLayout from './components/SettingsCardLayout.vue'
import SidebarVisibilitySettings from './components/SidebarVisibilitySettings.vue'
const cardLayout = ref(null)
import { useRoute, useRouter } from 'vue-router'
import auth from '@/api/auth.js'
import system from '@/api/system.js'
import volumes from '@/api/volumes.js'
import settings from '@/api/settings.js'
import Multiselect from '@/components/ui/Multiselect.vue'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import ActionButton from '@/components/ui/ActionButton.vue'
import Modal from '@/components/feedback/Modal.vue'
import SearchInput from '@/components/ui/SearchInput.vue'
import SegmentedTabs from '@/components/ui/SegmentedTabs.vue'
import SwitchToggle from '@/components/ui/SwitchToggle.vue'
import FormField from '@/components/forms/FormField.vue'
import DeploymentDefaultsFields from './components/DeploymentDefaultsFields.vue'
import ResourceWorkbench from '@/components/resource-workbench/ResourceWorkbench.vue'
import { useThemeStore, themes as colorThemes } from '@/stores/theme.js'
import { useIconStore } from '@/stores/icons.js'
import { useToast } from '@/composables/useToast.js'
import { useUiStore } from '@/stores/ui.js'
import { useOnboardingStore } from '@/stores/onboarding.js'
import NotificationPreferences from './NotificationPreferences.vue'
import {
  SETTINGS_CATEGORY_STORAGE_KEY,
  settingCategories,
  settingSections,
  getVisibleSettingSectionKeys,
  resolveSettingSectionTarget,
  resolveStoredSettingCategory
} from './settingsSections.js'
import SavedAIConnections from './SavedAIConnections.vue'
import aiConnectionsAPI from '@/api/aiConnections.js'
import {
  RemoteNodesSettings,
  LicenseSettingsPanel,
  GitHubAppSettingsPanel,
  EditionSettingsFields,
  editionSettingsCopy,
  createEditionSettingsFields,
  readEditionSettingsFields,
  getEditionServerFields,
  getEditionAiFields,
  loadEditionLicenseStatus
} from '@edition/settings-dependencies'
import { normalizeAIProtocol } from './aiModelPicker.js'
import { buildDeploymentPolicyUpdate, createDeploymentPolicyForm } from './nasProfile.js'

const isFullEdition = __TRADIS_EDITION__ === 'full'
let settingsDisposed = false
onBeforeUnmount(() => { settingsDisposed = true })

const toast = useToast()
const uiStore = useUiStore()
const onboarding = useOnboardingStore()
const route = useRoute()
const router = useRouter()

function onToggleOnboardingBanner(enabled) {
  if (enabled) {
    onboarding.reset()
    toast.success('已重新开启新手引导横幅')
  } else {
    onboarding.skip()
    toast.success('已关闭新手引导横幅')
  }
}

// 主题 store
const themeStore = useThemeStore()
const { isDark, currentTheme } = storeToRefs(themeStore)
const { toggleDarkMode, setTheme } = themeStore

// 图标 store
const iconStore = useIconStore()

// 图标集选项
const iconSets = [
  { id: 'lucide', name: 'Lucide' },
  { id: 'tabler', name: 'Tabler' }
]

const settingsSearchQuery = ref('')
const activeSettingCategory = ref(resolveStoredSettingCategory(localStorage.getItem(SETTINGS_CATEGORY_STORAGE_KEY)))
const settingCategoryTabs = settingCategories.map(category => ({
  value: category.key,
  label: category.label
}))
const settingsPageRef = ref(null)
const settingsMounted = ref(false)

const visibleSettingSections = computed(() => getVisibleSettingSectionKeys({
  activeCategory: activeSettingCategory.value,
  query: settingsSearchQuery.value,
  isGo: licenseStatus.value.tier === 'go'
}))

function isSettingSectionVisible(key) {
  return visibleSettingSections.value.has(key)
}

function selectSettingCategory(categoryKey) {
  if (!settingCategories.some((category) => category.key === categoryKey)) return
  activeSettingCategory.value = categoryKey
  settingsSearchQuery.value = ''
  settingsPageRef.value?.scrollTo({ top: 0, behavior: 'auto' })
}

async function scrollSettingSectionIntoView(sectionKey) {
  const target = resolveSettingSectionTarget(sectionKey)
  if (!target) return

  activeSettingCategory.value = target.category
  settingsSearchQuery.value = ''
  await nextTick()
  document.getElementById(target.elementId)?.scrollIntoView({ block: 'start', behavior: 'smooth' })

  const query = { ...route.query }
  delete query.section
  await router.replace({ query })
}

watch(
  () => route.query?.section,
  sectionKey => {
    if (settingsMounted.value && sectionKey) void scrollSettingSectionIntoView(sectionKey)
  }
)

watch(activeSettingCategory, category => {
  localStorage.setItem(SETTINGS_CATEGORY_STORAGE_KEY, category)
})


const volumeBackupStorageTemplates = {
  s3: [
    'AWS_S3_BUCKET_NAME=',
    'AWS_S3_PATH=tradis-volume-backups',
    'AWS_ACCESS_KEY_ID=',
    'AWS_SECRET_ACCESS_KEY=',
    'AWS_ENDPOINT=s3.amazonaws.com',
    'AWS_ENDPOINT_PROTO=https',
    'AWS_ENDPOINT_INSECURE=false'
  ],
  webdav: [
    'WEBDAV_URL=',
    'WEBDAV_PATH=/tradis-volume-backups/',
    'WEBDAV_USERNAME=',
    'WEBDAV_PASSWORD=',
    'WEBDAV_URL_INSECURE=false'
  ]
}

// 设置图标集
const setIconSet = (set) => {
  iconStore.setIconSet(set)
}

// 设置表单
const aiConnectionsRevision = ref(0)
const settingsForm = ref({
  volumeBrowserProvider: 'dufs',
  navigationHiddenRetentionDays: 7,
  lanUrl: '',
  wanUrl: '',
  appStoreCDNURL: '',
  advancedMode: false,
  imageUpdateIntervalMinutes: 120,
  aiEnabled: false,
  aiBaseUrl: '',
  aiProtocol: 'openai-chat',
  aiApiKey: '',
  aiApiKeySet: false,
  aiApiKeyStored: false,
  aiApiKeySource: '',
  aiModel: '',
  aiUtilityModel: '',
  aiTemperature: 0.7,
  aiMaxTokens: null,
  aiAllowCreateCategory: true,
  aiNavigationPrompt: '',
  aiComposePrompt: '',
  volumeBackupEnabled: false,
  volumeBackupImage: 'offen/docker-volume-backup:latest',
  volumeBackupEnv: '',
  volumeBackupEnvSet: false,
  volumeBackupEnvStored: false,
  volumeBackupCronExpression: '@daily',
  volumeBackupVolumes: [],
  volumeBackupArchiveDir: '',
  volumeBackupMountDockerSock: true,
})
const editionFields = ref(createEditionSettingsFields())
const fullServiceFieldsRef = ref(null)

// 当前管理员账号
const currentUsername = ref('')
const currentUserError = ref('')
const currentUserLoading = ref(false)
const usernameForm = ref({ newUsername: '', currentPassword: '' })

// 密码表单
const passwordForm = ref({
  oldPassword: '',
  newPassword: '',
  confirmPassword: ''
})

// 端口分配设置
const allocSettings = ref({
  start: 50000,
  end: 51000,
  allowAutoAllocPort: false
})

// 卷选项
const volumeOptions = ref([])
const volumeBackupStoragePreset = ref('s3')
const deploymentPolicyForm = ref(createDeploymentPolicyForm())
const deploymentPolicyTarget = ref('local'), deploymentPolicyTargets = ref([]), deploymentPolicyMetadata = ref({})
const deploymentPolicyTargetChannels = computed(() => deploymentPolicyTargets.value.find(target => target.id === deploymentPolicyTarget.value)?.channels || [])
const deploymentPolicyLoadedTarget = ref('')
let deploymentPolicyRequest = 0

// 加载状态
const loading = ref(false)
const pageRefreshing = ref(true)
const passwordLoading = ref(false)
const usernameLoading = ref(false)
const accountBusy = computed(() => pageRefreshing.value || loading.value || currentUserLoading.value || usernameLoading.value || passwordLoading.value)
const advancedModeLoading = ref(false)
const diagnosticExporting = ref(false)
const serverLoading = ref(false)
const browserSettingsSaving = ref(false)
const navigationSettingsSaving = ref(false)
const deploymentPolicyLoading = ref(false)
const deploymentPolicySaving = ref(false)
const isGitHubTemplateSource = computed(() => {
  try {
    return ['github.com', 'raw.githubusercontent.com'].includes(new URL(settingsForm.value.appStoreCDNURL).hostname)
  } catch {
    return false
  }
})
const licenseStatus = ref({
  tier: 'free',
  state: 'free',
  features: [],
  installation_id: '',
  subscription_expires_at: '',
  last_error: ''
})
const aiSaving = ref(false)
const volumeBackupSaving = ref(false)
const volumeBackupRebuilding = ref(false)
const allocLoading = ref(false)
const notificationPreferencesRef = ref(null)

const loadLicenseStatus = async () => {
  if (!isFullEdition) return
  try {
    const result = await loadEditionLicenseStatus()
    licenseStatus.value = { ...licenseStatus.value, ...(result || {}) }
  } catch (error) {
    console.error('加载许可证状态失败:', error)
  }
}

function onLicenseStatusChange(status) {
  licenseStatus.value = { ...licenseStatus.value, ...(status || {}) }
}

// 同步高级模式到 localStorage
const syncAdvancedModeLocal = () => {
  localStorage.setItem('advancedMode', settingsForm.value.advancedMode ? '1' : '0')
  window.dispatchEvent(new Event('advanced-mode-change'))
}

const loadDeploymentPolicyTargets = async () => {
  if (!isFullEdition || !settings.listDeploymentDefaultTargets) return
  try {
    deploymentPolicyTargets.value = await settings.listDeploymentDefaultTargets() || []
  } catch { /* Local defaults remain available without a NAS subscription. */ }
}

const loadDeploymentPolicy = async () => {
  const target = deploymentPolicyTarget.value, ticket = ++deploymentPolicyRequest
  deploymentPolicyMetadata.value = {}
  deploymentPolicyLoadedTarget.value = ''
  deploymentPolicyForm.value = createDeploymentPolicyForm({}, { scopedNAS: target !== 'local' })
  deploymentPolicyLoading.value = true
  try {
    const response = await settings.getDeploymentDefaults(target)
    if (ticket !== deploymentPolicyRequest || target !== deploymentPolicyTarget.value) return
    deploymentPolicyMetadata.value = response || {}
    deploymentPolicyForm.value = createDeploymentPolicyForm(response?.profile || {}, { scopedNAS: target !== 'local', defaultSuggestions: response?.defaultSuggestions })
    deploymentPolicyLoadedTarget.value = target
  } catch (error) {
    console.error('加载 NAS 部署默认值失败:', error)
    toast.error('加载 NAS 部署默认值失败: ' + (error.message || '未知错误'))
  } finally {
    if (ticket === deploymentPolicyRequest) deploymentPolicyLoading.value = false
  }
}

const saveDeploymentPolicy = async () => {
  const target = deploymentPolicyTarget.value
  if (deploymentPolicyLoading.value || deploymentPolicySaving.value || deploymentPolicyLoadedTarget.value !== target || target !== 'local' && !deploymentPolicyMetadata.value.scope) return
  const payload = buildDeploymentPolicyUpdate(deploymentPolicyForm.value, { includePorts: target !== 'local', omitEmptyIdentity: target !== 'local' })
  if (target !== 'local') { payload.scope = deploymentPolicyMetadata.value.scope; payload.expectedVersion = deploymentPolicyMetadata.value.version }
  if (['puid', 'pgid'].some(key => payload[key] !== undefined && (!Number.isInteger(payload[key]) || payload[key] < 0))) {
    toast.warning('PUID 和 PGID 必须是大于或等于 0 的整数')
    return
  }

  deploymentPolicySaving.value = true
  try {
    const response = await settings.updateDeploymentDefaults(payload, target)
    if (target !== deploymentPolicyTarget.value) return
    deploymentPolicyMetadata.value = response || {}
    deploymentPolicyForm.value = createDeploymentPolicyForm(response?.profile || {}, { scopedNAS: target !== 'local', defaultSuggestions: response?.defaultSuggestions })
    toast.success('NAS 部署默认值已保存')
  } catch (error) {
    console.error('保存 NAS 部署默认值失败:', error)
    toast.error('保存 NAS 部署默认值失败: ' + (error.message || '未知错误'))
  } finally {
    deploymentPolicySaving.value = false
  }
}

// 加载设置
const lanAddresses = ref([])
async function discoverLANAddress() {
  if (settingsForm.value.lanUrl || !settings.getLANAddresses) return
  try {
    const result = await settings.getLANAddresses()
    if (settingsDisposed) return
    lanAddresses.value = result.addresses || []
    if (!settingsForm.value.lanUrl && result.suggested) settingsForm.value.lanUrl = result.suggested
  } catch { /* Manual address entry remains available. */ }
}

const loadSettings = async () => {
  loading.value = true
  try {
    const res = await settings.getGlobal()
    if (settingsDisposed) return
    if (res) {
      settingsForm.value = {
        ...settingsForm.value,
        lanUrl: res.lanUrl || '',
        wanUrl: res.wanUrl || '',
        appStoreCDNURL: res.appStoreCDNURL || '',
        advancedMode: !!res.advancedMode,
        imageUpdateIntervalMinutes: res.imageUpdateIntervalMinutes || 120,
        volumeBrowserProvider: res.volumeBrowserProvider === 'filebrowser' ? 'filebrowser' : 'dufs',
        navigationHiddenRetentionDays: res.navigationHiddenRetentionDays ?? 7,
        aiEnabled: !!res.aiEnabled,
        aiBaseUrl: res.aiBaseUrl || '',
        aiProtocol: normalizeAIProtocol(res.aiProtocol),
        aiApiKey: '',
        aiApiKeySet: !!res.aiApiKeySet,
        aiApiKeyStored: !!res.aiApiKeyStored,
        aiApiKeySource: res.aiApiKeySource || '',
        aiModel: res.aiModel || '',
        aiUtilityModel: res.aiUtilityModel || '',
        aiTemperature: typeof res.aiTemperature === 'number' ? res.aiTemperature : 0.7,
        aiMaxTokens: Number(res.aiMaxTokens) || null,
        aiAllowCreateCategory: typeof res.aiAllowCreateCategory === 'boolean' ? res.aiAllowCreateCategory : true,
        aiNavigationPrompt: res.aiNavigationPrompt || '',
        aiComposePrompt: res.aiComposePrompt || '',
        volumeBackupEnabled: !!res.volumeBackupEnabled,
        volumeBackupImage: res.volumeBackupImage || 'offen/docker-volume-backup:latest',
        volumeBackupEnv: '',
        volumeBackupEnvSet: !!res.volumeBackupEnvSet,
        volumeBackupEnvStored: !!res.volumeBackupEnvStored,
        volumeBackupCronExpression: res.volumeBackupCronExpression || '@daily',
        volumeBackupVolumes: Array.isArray(res.volumeBackupVolumes) ? res.volumeBackupVolumes : [],
        volumeBackupArchiveDir: res.volumeBackupArchiveDir || '',
        volumeBackupMountDockerSock: typeof res.volumeBackupMountDockerSock === 'boolean' ? res.volumeBackupMountDockerSock : true,
      }
      editionFields.value = readEditionSettingsFields(res)
      
      if (res.allocPortStart) allocSettings.value.start = res.allocPortStart
      if (res.allocPortEnd) allocSettings.value.end = res.allocPortEnd
      if (typeof res.allowAutoAllocPort === 'boolean') {
        allocSettings.value.allowAutoAllocPort = res.allowAutoAllocPort
      }

      syncAdvancedModeLocal()
      void discoverLANAddress()
    }
  } catch (error) {
    console.error('加载设置失败:', error)
    toast.error('加载设置失败: ' + (error.message || '未知错误'))
  } finally {
    loading.value = false
  }
}

// 刷新


// 保存高级模式
const saveAdvancedMode = async (requestedValue) => {
  const next = typeof requestedValue === 'boolean'
    ? requestedValue
    : !settingsForm.value.advancedMode
  if (next === settingsForm.value.advancedMode) return
  const tip = next
    ? '开启后将允许修改并保存高风险的 YAML 配置入口，建议仅在明确知道修改内容时使用。是否继续？'
    : '关闭后将禁用高风险的 YAML 编辑与保存入口。是否继续？'
  
  const confirmed = await uiStore.confirm({
    type: next ? 'warning' : 'info',
    title: next ? '开启高级模式' : '关闭高级模式',
    message: tip,
    confirmText: next ? '开启' : '关闭'
  })
  if (!confirmed) return
  
  advancedModeLoading.value = true
  try {
    await settings.saveGlobal({ advancedMode: next })
    settingsForm.value.advancedMode = next
    syncAdvancedModeLocal()
    toast.success(next ? '高级模式已开启' : '高级模式已关闭')
  } catch (error) {
    console.error('保存失败:', error)
    toast.error('保存失败: ' + (error.message || '未知错误'))
  } finally {
    advancedModeLoading.value = false
  }
}

const loadCurrentUser = async () => {
  if (currentUserLoading.value || usernameLoading.value || passwordLoading.value) return
  currentUserLoading.value = true
  currentUserError.value = ''
  try {
    const data = await auth.getMe()
    currentUsername.value = data.username
  } catch (error) {
    currentUserError.value = error.message || '未知错误'
    toast.error('加载管理员账号失败: ' + currentUserError.value)
  } finally {
    currentUserLoading.value = false
  }
}

const updateUsername = async () => {
  if (accountBusy.value || !currentUsername.value) return
  const newUsername = usernameForm.value.newUsername.trim()
  if (!newUsername) {
    toast.warning('请输入新管理员账号')
    return
  }
  if (Array.from(newUsername).length > 64 || /[\p{White_Space}\p{Cc}\uD800-\uDFFF]/u.test(newUsername)) {
    toast.warning('账号最多 64 个字符，不能包含空白或控制字符')
    return
  }
  if (newUsername === currentUsername.value) {
    toast.warning('新账号不能与当前账号相同')
    return
  }
  if (!usernameForm.value.currentPassword) {
    toast.warning('请输入当前密码')
    return
  }

  usernameLoading.value = true
  try {
    const data = await auth.changeUsername({
      newUsername,
      currentPassword: usernameForm.value.currentPassword
    })
    if (data?.token) localStorage.setItem('token', data.token)
    currentUsername.value = data.username
    if (localStorage.getItem('rememberedUsername') !== null) {
      localStorage.setItem('rememberedUsername', data.username)
    }
    usernameForm.value = { newUsername: '', currentPassword: '' }
    toast.success('管理员账号修改成功')
  } catch (error) {
    toast.error('修改管理员账号失败: ' + (error.message || '未知错误'))
  } finally {
    usernameLoading.value = false
  }
}

// 修改密码
const updatePassword = async () => {
  if (accountBusy.value) return
  if (!passwordForm.value.oldPassword) {
    toast.warning('请输入当前密码')
    return
  }
  if (!passwordForm.value.newPassword) {
    toast.warning('请输入新密码')
    return
  }
  if (passwordForm.value.newPassword.length < 8) {
    toast.warning('新密码至少需要8个字符')
    return
  }
  if (passwordForm.value.newPassword !== passwordForm.value.confirmPassword) {
    toast.warning('两次输入的新密码不一致')
    return
  }
  
  passwordLoading.value = true
  try {
		const data = await auth.changePassword({
			oldPassword: passwordForm.value.oldPassword,
			newPassword: passwordForm.value.newPassword
		})
		if (data?.token) {
			localStorage.setItem('token', data.token)
		}
    toast.success('密码修改成功')
    passwordForm.value = { oldPassword: '', newPassword: '', confirmPassword: '' }
  } catch (error) {
    console.error('修改密码失败:', error)
    toast.error('修改密码失败: ' + (error.message || '未知错误'))
  } finally {
    passwordLoading.value = false
  }
}

// 保存服务配置
const saveServerSettings = async () => {
  serverLoading.value = true
  try {
    await settings.saveGlobal({
      lanUrl: settingsForm.value.lanUrl,
      wanUrl: settingsForm.value.wanUrl,
      ...(!isFullEdition ? { appStoreCDNURL: settingsForm.value.appStoreCDNURL } : {}),
      ...getEditionServerFields(editionFields.value),
      advancedMode: settingsForm.value.advancedMode,
      imageUpdateIntervalMinutes: settingsForm.value.imageUpdateIntervalMinutes
    })
    syncAdvancedModeLocal()
    await fullServiceFieldsRef.value?.refresh?.()
    toast.success('配置已保存')
  } catch (error) {
    console.error('保存失败:', error)
    toast.error('保存失败: ' + (error.message || '未知错误'))
  } finally {
    serverLoading.value = false
  }
}

async function saveBrowserSettings() {
  if (browserSettingsSaving.value) return
  browserSettingsSaving.value = true
  try { await settings.saveGlobal({ volumeBrowserProvider: settingsForm.value.volumeBrowserProvider }); if (!settingsDisposed) toast.success('浏览器配置已保存') }
  catch (error) { if (!settingsDisposed) toast.error(error.message || '保存浏览器配置失败') }
  finally { browserSettingsSaving.value = false }
}
async function saveNavigationSettings() {
  if (navigationSettingsSaving.value) return
  const days = Number(settingsForm.value.navigationHiddenRetentionDays)
  if (!Number.isInteger(days) || days < 1 || days > 365) { toast.warning('保留天数请填写 1 到 365 的整数'); return }
  navigationSettingsSaving.value = true
  try { await settings.saveGlobal({ navigationHiddenRetentionDays: days }); if (!settingsDisposed) toast.success('导航配置已保存') }
  catch (error) { if (!settingsDisposed) toast.error(error.message || '保存导航配置失败') }
  finally { navigationSettingsSaving.value = false }
}

// 保存端口分配设置
const saveAllocSettings = async () => {
  if (!allocSettings.value.start || !allocSettings.value.end) {
    toast.warning('请输入端口范围')
    return
  }
  if (allocSettings.value.end <= allocSettings.value.start) {
    toast.warning('结束端口必须大于起始端口')
    return
  }
  
  allocLoading.value = true
  try {
    await settings.saveGlobal({
      allocPortStart: allocSettings.value.start,
      allocPortEnd: allocSettings.value.end,
      allowAutoAllocPort: allocSettings.value.allowAutoAllocPort
    })
    syncAdvancedModeLocal()
    toast.success('端口分配设置已保存')
  } catch (error) {
    console.error('保存失败:', error)
    toast.error('保存失败: ' + (error.message || '未知错误'))
  } finally {
    allocLoading.value = false
  }
}

// 刷新卷列表
const refreshVolumeOptions = async () => {
  try {
    const res = await volumes.list()
    const list = Array.isArray(res?.Volumes) ? res.Volumes : []
    volumeOptions.value = list.map((v) => v?.Name).filter(Boolean).sort()
  } catch (e) {
    volumeOptions.value = []
  }
}

function parseEnvLines(text) {
  const result = []
  const index = new Map()
  String(text || '').split('\n').forEach((line) => {
    const trimmed = line.trim()
    if (!trimmed || trimmed.startsWith('#') || !trimmed.includes('=')) {
      if (trimmed) result.push(line)
      return
    }
    const key = trimmed.split('=', 1)[0].trim()
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(key)) {
      result.push(line)
      return
    }
    if (index.has(key)) {
      result[index.get(key)] = line
      return
    }
    index.set(key, result.length)
    result.push(line)
  })
  return { result, index }
}

function upsertEnvTemplate(current, template) {
  const { result, index } = parseEnvLines(current)
  template.forEach((line) => {
    const key = line.split('=', 1)[0].trim()
    if (index.has(key)) {
      result[index.get(key)] = line
      return
    }
    index.set(key, result.length)
    result.push(line)
  })
  return result.join('\n').trim()
}

function applyVolumeBackupStoragePreset() {
  const template = volumeBackupStorageTemplates[volumeBackupStoragePreset.value] || volumeBackupStorageTemplates.s3
  settingsForm.value.volumeBackupEnv = upsertEnvTemplate(settingsForm.value.volumeBackupEnv, template)
  toast.info(volumeBackupStoragePreset.value === 'webdav' ? '已写入 WebDAV 模板' : '已写入 S3 模板')
}

// 保存卷备份设置
const saveVolumeBackupSettings = async () => {
  volumeBackupSaving.value = true
  try {
    const payload = {
      volumeBackupEnabled: settingsForm.value.volumeBackupEnabled,
      volumeBackupImage: settingsForm.value.volumeBackupImage,
      volumeBackupCronExpression: settingsForm.value.volumeBackupCronExpression,
      volumeBackupVolumes: settingsForm.value.volumeBackupVolumes,
      volumeBackupArchiveDir: settingsForm.value.volumeBackupArchiveDir,
      volumeBackupMountDockerSock: settingsForm.value.volumeBackupMountDockerSock
    }
    if (settingsForm.value.volumeBackupEnv !== '') {
      payload.volumeBackupEnv = settingsForm.value.volumeBackupEnv
    }
    await settings.saveGlobal(payload)
    settingsForm.value.volumeBackupEnv = ''
    const res = await settings.getGlobal()
    settingsForm.value.volumeBackupEnvSet = !!res?.volumeBackupEnvSet
    settingsForm.value.volumeBackupEnvStored = !!res?.volumeBackupEnvStored
    syncAdvancedModeLocal()
    toast.success('卷备份配置已保存')
  } catch (error) {
    console.error('保存失败:', error)
    toast.error('保存失败: ' + (error.message || '未知错误'))
  } finally {
    volumeBackupSaving.value = false
  }
}


// 重建卷备份容器
const rebuildVolumeBackup = async () => {
  if (!settingsForm.value.volumeBackupEnabled) {
    toast.warning('请先启用卷备份')
    return
  }
  const confirmed = await uiStore.confirm({
    type: 'warning',
    title: '重建卷备份容器',
    message: '确定要重建卷备份容器吗？',
    confirmText: '重建'
  })
  if (!confirmed) return
  
  volumeBackupRebuilding.value = true
  try {
    await system.rebuildVolumeBackup()
    toast.success('已触发重建')
  } catch (error) {
    console.error('重建失败:', error)
    toast.error('重建失败: ' + (error.message || '未知错误'))
  } finally {
    volumeBackupRebuilding.value = false
  }
}

// 保存 AI 设置
const saveAiEnabled = async (enabled) => {
  if (aiSaving.value || settingsDisposed) return
  aiSaving.value = true
  try { await settings.saveGlobal({ aiEnabled: enabled }) }
  catch { if (!settingsDisposed) { settingsForm.value.aiEnabled = !enabled; toast.error('保存失败，请重试') } }
  finally { if (!settingsDisposed) aiSaving.value = false }
}
const resetAiBehavior = async () => {
  if (aiSaving.value) return
  aiSaving.value = true
  try {
    const defaults = await aiConnectionsAPI.behaviorDefaults()
    if (settingsDisposed) return
    await settings.saveGlobal(defaults)
    if (settingsDisposed) return
    Object.assign(settingsForm.value, {
      aiAllowCreateCategory: defaults.aiAllowCreateCategory,
      aiNavigationPrompt: defaults.aiNavigationPrompt,
      aiComposePrompt: defaults.aiComposePrompt
    })
    if (isFullEdition) editionFields.value.aiAgentPrompt = defaults.aiAgentPrompt
    toast.success('已恢复默认')
  } catch { if (!settingsDisposed) toast.error('恢复失败，请重试') }
  finally { if (!settingsDisposed) aiSaving.value = false }
}
const saveAiSettings = async () => {
  if (aiSaving.value || settingsDisposed) return
  aiSaving.value = true
  try {
    await settings.saveGlobal({
      aiAllowCreateCategory: settingsForm.value.aiAllowCreateCategory,
      aiNavigationPrompt: settingsForm.value.aiNavigationPrompt,
      aiComposePrompt: settingsForm.value.aiComposePrompt,
      ...getEditionAiFields(editionFields.value)
    })
    if (!settingsDisposed) toast.success('已保存')
  } catch { if (!settingsDisposed) toast.error('保存失败，请重试') }
  finally { if (!settingsDisposed) aiSaving.value = false }
}

function diagnosticFilename(now = new Date()) {
  const pad = value => String(value).padStart(2, '0')
  return `tradis-diagnostics-${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}.zip`
}

async function exportDiagnosticBundle() {
  diagnosticExporting.value = true
  try {
    const blob = await system.exportDiagnostics()
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = diagnosticFilename()
    document.body.appendChild(anchor)
    anchor.click()
    anchor.remove()
    URL.revokeObjectURL(url)
    toast.success('诊断包已导出')
  } catch (error) {
    console.error('导出诊断包失败:', error)
    toast.error('导出诊断包失败: ' + (error.message || '未知错误'))
  } finally {
    diagnosticExporting.value = false
  }
}

async function refreshSettingsPage() {
  if (accountBusy.value) return
  pageRefreshing.value = true
  try {
    await Promise.all([
      loadCurrentUser(),
      loadSettings(),
      loadDeploymentPolicyTargets(),
      loadDeploymentPolicy(),
      refreshVolumeOptions(),
      notificationPreferencesRef.value?.refresh?.()
    ])
    if (isFullEdition) {
      await Promise.all([fullServiceFieldsRef.value?.refresh?.(), loadLicenseStatus()])
    }
    toast.success('设置已刷新')
  } finally {
    pageRefreshing.value = false
  }
}

onMounted(async () => {
  settingsMounted.value = true
  themeStore.init()
  loadDeploymentPolicyTargets()
  const currentUserRequest = loadCurrentUser()
  try {
    await Promise.all([
      currentUserRequest,
      loadSettings(),
      loadDeploymentPolicy(),
      refreshVolumeOptions(),
      ...(isFullEdition ? [fullServiceFieldsRef.value?.refresh?.(), loadLicenseStatus()] : [])
    ])
    if (route.query?.section) await scrollSettingSectionIntoView(route.query.section)
  } finally {
    pageRefreshing.value = false
  }
})
</script>

<style scoped>
.reference-links { display: grid; gap: 12px; }
.reference-links a { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 14px; border: 1px solid var(--border-subtle); border-radius: 8px; background: var(--bg-elevated); color: var(--text-primary); text-decoration: none; }
.reference-links a:hover { background: var(--bg-hover); border-color: var(--border-default); }
.reference-links strong, .reference-links small { display: block; }
.reference-links strong { font-size: var(--text-body-size); font-weight: 600; }
.reference-links small { margin-top: 4px; font-size: var(--text-meta-size); color: var(--text-secondary); }
.settings-workbench {
  --resource-toolbar-search-width: 360px;
  --resource-accent: var(--color-primary-500);
}

.settings-page {
  box-sizing: border-box;
  width: 100%;
  height: 100%;
  min-height: 0;
  padding: 0 2px 24px;
  overflow-y: auto;
  scrollbar-gutter: stable;
}

.toolbar-right,
.secondary-btn,
.settings-category-tabs {
  display: flex;
  align-items: center;
}

.toolbar-right {
  flex: 0 0 auto;
}

.secondary-btn {
  justify-content: center;
  gap: 7px;
  min-height: var(--control-height);
  padding: 0 14px;
  border: 1px solid var(--action-secondary-border);
  border-radius: 9px;
  background: var(--action-secondary-bg);
  color: var(--text-primary);
  font-family: var(--font-sans, Inter, ui-sans-serif, system-ui, sans-serif);
  font-size: var(--text-body-size);
  font-weight: 500;
  cursor: pointer;
  transition: background-color var(--motion-duration-quick) var(--motion-ease-out), border-color var(--motion-duration-quick) var(--motion-ease-out), color var(--motion-duration-quick) var(--motion-ease-out);
}

.secondary-btn:hover:not(:disabled) {
  border-color: var(--border-default);
  background: var(--action-secondary-hover);
  color: var(--text-primary);
}

.secondary-btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.settings-category-tabs {
  flex: 1 1 auto;
  min-width: 0;
  gap: 4px;
  padding: 3px;
  overflow-x: auto;
  border: 1px solid var(--border-subtle);
  border-radius: var(--control-radius);
  background: var(--bg-secondary);
  scrollbar-width: none;
}

.settings-category-tabs::-webkit-scrollbar {
  display: none;
}

.settings-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 280px;
  width: min(100%, 960px);
  margin-inline: auto;
  color: var(--text-tertiary);
  border: 1px solid var(--border-subtle);
  border-radius: 12px;
  background: var(--resource-panel, var(--bg-primary));
}

.settings-empty strong {
  color: var(--text-primary);
  font-size: var(--text-body-size);
}

.settings-empty span {
  font-size: var(--text-body-size);
}

/* 设置卡片 */
.settings-card {
  display: block;
  width: 100%;
  margin-bottom: 16px;
  break-inside: avoid-column;
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  border-radius: 12px;
  overflow: hidden;
  scroll-margin-top: 8px;
  transition: border-color var(--motion-duration-quick) var(--motion-ease-out), box-shadow var(--motion-duration-quick) var(--motion-ease-out);
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-shadow);
}

.settings-card:hover {
  border-color: var(--section-border);
  box-shadow: var(--surface-hover-shadow);
}

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: 52px;
  padding: 12px 18px;
  border-bottom: 1px solid var(--section-border);
  background: var(--section-surface);
}

.card-title {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: var(--text-section-size);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0;
}

.card-icon {
  color: var(--status-primary-fg);
  flex-shrink: 0;
}

.card-body {
  padding: 18px;
}

.setting-disclosure {
  overflow: hidden;
  border: 1px solid var(--border-subtle);
  border-radius: 9px;
  background: var(--bg-secondary);
}

.setting-disclosure + .setting-disclosure,
.setting-disclosure + .form-actions {
  margin-top: 12px;
}

.setting-disclosure__summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-height: 48px;
  padding: 9px 12px;
  color: var(--text-primary);
  cursor: pointer;
  list-style: none;
  transition: background-color var(--motion-duration-quick) var(--motion-ease-out);
}

.setting-disclosure__summary::-webkit-details-marker {
  display: none;
}

.setting-disclosure__summary:hover {
  background: var(--bg-tertiary);
}

.setting-disclosure__summary > span {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 2px;
}

.setting-disclosure__summary strong {
  font-size: var(--text-body-size);
  font-weight: 600;
}

.setting-disclosure__summary small {
  overflow: hidden;
  color: var(--text-tertiary);
  font-size: var(--text-meta-size);
  font-weight: 400;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.setting-disclosure__summary > svg {
  flex: 0 0 auto;
  color: var(--text-tertiary);
  transition: transform var(--motion-duration-quick) var(--motion-ease-out);
}

.setting-disclosure[open] .setting-disclosure__summary > svg {
  transform: rotate(180deg);
}

.setting-disclosure__body {
  padding: 14px 12px 12px;
  border-top: 1px solid var(--border-subtle);
  background: var(--bg-elevated);
}

.profile-textarea {
  min-height: 58px;
  font-family: var(--font-sans, Inter, ui-sans-serif, system-ui, sans-serif);
}


/* 表单样式 */
.form-group {
  margin-bottom: 16px;
}

.form-group:last-child {
  margin-bottom: 0;
}

.form-label {
  display: block;
  font-size: var(--text-body-size);
  font-weight: 500;
  color: var(--text-primary);
  margin-bottom: 6px;
}

.form-input,
.form-textarea {
  box-sizing: border-box;
  width: 100%;
  padding: 10px 12px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--control-radius);
  background: var(--bg-elevated);
  color: var(--text-primary);
  font-size: var(--text-body-size);
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
}

.form-input:focus,
.form-textarea:focus {
  outline: none;
  border-color: var(--color-primary-500);
  box-shadow: 0 0 0 3px var(--ring-primary);
}

.form-textarea {
  resize: vertical;
  min-height: 80px;
  font-family: var(--font-mono, 'JetBrains Mono', monospace);
}

.inline-field {
  display: flex;
  gap: 10px;
  align-items: center;
  flex-wrap: wrap;
}

.inline-field .form-input {
  flex: 1 1 220px;
  width: auto;
}

.form-hint {
  font-size: var(--text-meta-size);
  color: var(--text-tertiary);
  margin: 6px 0 0;
}

.ai-preset-list {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
  margin-top: 8px;
}

.ai-models-error {
  color: var(--status-danger-fg);
}

.ai-preset-card {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
  width: 100%;
  min-width: 0;
  overflow-wrap: anywhere;
  padding: 12px;
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  background: var(--bg-secondary);
  text-align: left;
  cursor: pointer;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
}

.ai-preset-card:hover {
  border-color: var(--color-primary-500);
  box-shadow: 0 0 0 3px var(--ring-primary);
}

.ai-preset-name {
  font-size: var(--text-body-size);
  font-weight: 600;
  color: var(--text-primary);
}

.ai-preset-endpoint {
  font-size: var(--text-meta-size);
  color: var(--status-primary-fg);
}

.ai-preset-model {
  font-size: var(--text-meta-size);
  color: var(--text-tertiary);
}

@media (max-width: 1100px) {
  .ai-preset-list { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}

.setting-hint {
  margin: 6px 0 0;
  color: var(--text-tertiary);
  font-size: var(--text-meta-size);
  line-height: 1.5;
}

/* 主题色选择器 */
.color-theme-selector {
  display: grid;
  gap: 10px;
}

.theme-layer-preview {
  display: flex;
  overflow: hidden;
  border: 1px solid var(--border-default);
  border-radius: var(--control-radius);
}
.theme-layer {
  flex: 1;
  padding: 8px 4px;
  text-align: center;
  font-size: var(--text-meta-size);
}
.theme-layer--header { background: var(--chrome-bg); color: var(--chrome-fg); }
.theme-layer--sidebar { background: var(--sidebar-bg); color: var(--sidebar-ink); }
.theme-layer--panel { background: var(--bg-elevated); color: var(--text-primary); }
.theme-layer--action { background: var(--action-primary-bg); color: var(--action-primary-fg); }

/* 图标集选择器 */
.icon-set-selector {
  display: flex;
  gap: 12px;
  flex-wrap: wrap;
}

.icon-set-btn {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 14px;
  border: 2px solid var(--border-subtle);
  border-radius: 8px;
  background: var(--bg-secondary);
  color: var(--text-secondary);
  font-size: var(--text-body-size);
  cursor: pointer;
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
}

.icon-set-btn:hover {
  border-color: var(--color-primary-400);
}

.icon-set-btn.active {
  border-color: var(--color-primary-500);
  background: var(--bg-selected);
}

.icon-preview {
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--status-primary-fg);
}

.icon-set-name {
  font-size: var(--text-body-size);
  color: var(--text-primary);
}

/* 范围输入 */
.range-inputs {
  display: flex;
  align-items: center;
  gap: 12px;
}

.range-inputs .form-input {
  flex: 1;
}

.range-separator {
  color: var(--text-secondary);
  font-weight: 500;
}

/* 警告提示 */
.alert {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  border-radius: 8px;
  font-size: var(--text-body-size);
  margin-top: 8px;
}

.alert-warning {
  background: var(--color-warning-100);
  border: 1px solid var(--color-warning-200);
  color: var(--status-warning-fg);
}

.alert-success {
  background: var(--color-success-100);
  border: 1px solid var(--color-success-200);
  color: var(--status-success-fg);
}

.alert-danger {
  background: var(--color-danger-100);
  border: 1px solid var(--color-danger-200);
  color: var(--status-danger-fg);
}

.alert-detail {
  margin-top: 4px;
  font-size: var(--text-meta-size);
  color: var(--text-secondary);
  word-break: break-all;
}

.alert svg {
  stroke: currentColor;
  fill: none;
  stroke-width: 2;
  stroke-linecap: round;
  stroke-linejoin: round;
  flex-shrink: 0;
}

/* 按钮组 */
.form-actions {
  display: flex;
  gap: 10px;
  margin-top: 12px;
  flex-wrap: wrap;
}

.form-actions.ai-settings-actions {
  flex-direction: row;
  flex-wrap: nowrap;
}

.ai-settings-actions .btn {
  white-space: nowrap;
}

.btn {
  position: relative;
  overflow: hidden;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: var(--control-height);
  padding: 0 16px;
  border-radius: var(--control-radius);
  font-size: var(--text-body-size);
  font-weight: 500;
  cursor: pointer;
  transition:
    box-shadow var(--motion-duration-quick) var(--motion-ease-out),
    background-color var(--motion-duration-quick) var(--motion-ease-out),
    border-color var(--motion-duration-quick) var(--motion-ease-out),
    opacity var(--motion-duration-quick) var(--motion-ease-out);
  border: none;
}

.btn-primary {
  background: var(--action-primary-bg);
  color: var(--action-primary-fg);
}

.btn-primary:hover:not(:disabled) {

  background: var(--action-primary-hover);
}

.btn-default {
  background: var(--action-secondary-bg);
  color: var(--text-primary);
  border: 1px solid var(--action-secondary-border);
}

.btn-default:hover:not(:disabled) {
  background: var(--action-secondary-hover);
}

.btn-danger {
  background: transparent;
  color: var(--status-danger-fg);
  border: 1px solid var(--color-danger-200);
}

.btn-danger:hover:not(:disabled) {
  background: var(--status-danger-bg);
}

.btn-warning {
  background: var(--bg-elevated);
  color: var(--status-warning-fg);
  border: 1px solid var(--color-warning-200);
}

.btn-warning:hover:not(:disabled) {
  background: var(--status-warning-bg);
}

.btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.settings-page button:not(:disabled):active {
}

.btn.is-loading {
  cursor: wait;
  opacity: 0.88;
  transform: none;
  box-shadow: inset 0 0 0 1px color-mix(in srgb, currentColor 12%, transparent);
}

.btn.is-loading::before {
  content: '';
  position: absolute;
  right: 9px;
  top: 50%;
  z-index: 2;
  width: 14px;
  height: 14px;
  margin-top: -7px;
  border: 2px solid color-mix(in srgb, currentColor 32%, transparent);
  border-top-color: currentColor;
  border-radius: 50%;
  animation: resource-refresh-spin 0.7s linear infinite;
  pointer-events: none;
}

.btn-spinner {
  display: none;
}

.btn-default.is-loading::before,
.btn-danger.is-loading::before,
.btn-warning.is-loading::before {
  border-color: color-mix(in srgb, var(--text-primary) 24%, transparent);
  border-top-color: var(--text-primary);
}

/* 间距工具 */
.mt-2 {
  margin-top: 8px;
}

/* 响应式 */
@media (max-width: 1200px) {
  .settings-category-tabs {
    flex: 1 1 220px;
  }
}

@media (max-width: 640px) {
  .settings-page {
    padding: 0 0 16px;
  }

  .settings-workbench {
    --resource-toolbar-search-width: 100%;
  }

  .toolbar-right,
  .secondary-btn {
    width: 100%;
  }
  
  .range-inputs {
    flex-direction: column;
    align-items: stretch;
  }
  
  .range-separator {
    text-align: center;
  }
  
  .form-actions {
    flex-direction: column;
  }

  .ai-preset-list {
    grid-template-columns: 1fr;
  }

  .btn {
    width: 100%;
  }

  .ai-settings-actions {
    gap: 6px;
  }

  .ai-settings-actions .btn {
    width: auto;
    flex: 1;
    min-width: 0;
    padding: 0 6px;
    font-size: var(--text-meta-size);
  }
}

.btn-primary:active:not(:disabled) { background: var(--action-primary-active); }
</style>
