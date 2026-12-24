import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { AdminGroup } from '@/types'
import GroupsView from '@/views/admin/GroupsView.vue'
import AnthropicThinkingCompatField from '@/components/admin/group/AnthropicThinkingCompatField.vue'
import AnthropicTemperatureCompatField from '@/components/admin/group/AnthropicTemperatureCompatField.vue'
import GroupTagsModal from '@/components/admin/group/GroupTagsModal.vue'
import { adminAPI } from '@/api/admin'

const {
  listGroups,
  duplicateGroup,
  updateGroup,
  getModelAllowlistCandidates,
  getUsageSummary,
  getCapacitySummary,
  getLiveCapability,
  getGroupCategories,
  setDocumentation,
  showSuccess,
  showError
} = vi.hoisted(() => ({
  listGroups: vi.fn(),
  duplicateGroup: vi.fn(),
  updateGroup: vi.fn(),
  getModelAllowlistCandidates: vi.fn(),
  getUsageSummary: vi.fn(),
  getCapacitySummary: vi.fn(),
  getLiveCapability: vi.fn(),
  getGroupCategories: vi.fn(),
  setDocumentation: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn()
}))

const authState = vi.hoisted(() => ({ isSimpleMode: false }))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    groups: {
      list: listGroups,
      duplicate: duplicateGroup,
      getModelAllowlistCandidates,
      getUsageSummary,
      getCapacitySummary,
      getLiveCapability,
      getAll: vi.fn(),
      getAllIncludingInactive: vi.fn().mockResolvedValue([]),
      create: vi.fn(),
      update: updateGroup,
      delete: vi.fn(),
      updateSortOrder: vi.fn()
    },
    accounts: {
      list: vi.fn(),
      getById: vi.fn()
    },
    groupCategories: {
      list: getGroupCategories,
      setDocumentation,
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => authState
}))

vi.mock('@/stores/onboarding', () => ({
  useOnboardingStore: () => ({
    isCurrentStep: vi.fn(() => false),
    nextStep: vi.fn()
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key })
  }
})

const sourceGroup: AdminGroup = {
  id: 42,
  name: 'Primary',
  description: null,
  platform: 'openai',
  rate_multiplier: 1,
  rpm_limit: 0,
  is_exclusive: false,
  status: 'active',
  subscription_type: 'standard',
  daily_limit_usd: null,
  weekly_limit_usd: null,
  monthly_limit_usd: null,
  allow_image_generation: false,
  allow_batch_image_generation: false,
  image_rate_independent: false,
  image_rate_multiplier: 1,
  batch_image_discount_multiplier: 0.5,
  batch_image_hold_multiplier: 0.6,
  image_price_1k: null,
  image_price_2k: null,
  image_price_4k: null,
  image_price_8k: null,
  video_rate_independent: false,
  video_rate_multiplier: 1,
  video_price_480p: null,
  video_price_720p: null,
  video_price_1080p: null,
  web_search_price_per_call: null,
  peak_rate_enabled: false,
  peak_start: '',
  peak_end: '',
  peak_rate_multiplier: 1,
  claude_code_only: false,
  fallback_group_id: null,
  fallback_group_id_on_invalid_request: null,
  allow_messages_dispatch: false,
  default_mapped_model: '',
  messages_dispatch_model_config: undefined,
  require_oauth_only: false,
  require_privacy_set: false,
  created_at: '2026-07-16T00:00:00Z',
  updated_at: '2026-07-16T00:00:00Z',
  model_routing: null,
  model_routing_enabled: false,
  mcp_xml_inject: true,
  supported_model_scopes: [],
  account_count: 1,
  active_account_count: 1,
  rate_limited_account_count: 0,
  model_allowlist: undefined,
  sort_order: 10
}

const AppLayoutStub = defineComponent({
  template: '<main><slot /></main>'
})

const TablePageLayoutStub = defineComponent({
  template: '<section><slot name="filters" /><slot name="table" /><slot name="pagination" /></section>'
})

const DataTableStub = defineComponent({
  props: {
    data: { type: Array, default: () => [] },
    columns: { type: Array, default: () => [] },
    loading: { type: Boolean, default: false }
  },
  template: '<div><div v-for="row in data" :key="row.id"><slot name="cell-actions" :row="row" /></div></div>'
})

const BaseDialogStub = defineComponent({
  props: {
    show: { type: Boolean, default: false }
  },
  template: '<div v-if="show"><slot /><slot name="footer" /></div>'
})

function mountView() {
  return mount(GroupsView, {
    global: {
      stubs: {
        AppLayout: AppLayoutStub,
        TablePageLayout: TablePageLayoutStub,
        DataTable: DataTableStub,
        Pagination: true,
        BaseDialog: BaseDialogStub,
        ConfirmDialog: true,
        EmptyState: true,
        Select: true,
        PlatformIcon: true,
        Icon: true,
        GroupCapacityBadge: true,
        GroupRateMultipliersModal: true,
        GroupRPMOverridesModal: true,
        VueDraggable: true
      }
    }
  })
}

describe('GroupsView duplicate action', () => {
  beforeEach(() => {
    authState.isSimpleMode = false
    vi.mocked(adminAPI.groups.getAllIncludingInactive).mockResolvedValue([])
    localStorage.clear()
    vi.spyOn(console, 'error').mockImplementation(() => {})
    for (const fn of [
      listGroups,
      duplicateGroup,
      updateGroup,
      getModelAllowlistCandidates,
      getUsageSummary,
      getCapacitySummary,
      getLiveCapability,
      getGroupCategories,
      setDocumentation,
      showSuccess,
      showError
    ]) {
      fn.mockReset()
    }

    listGroups.mockResolvedValue({
      items: [sourceGroup],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1
    })
    duplicateGroup.mockResolvedValue({
      ...sourceGroup,
      id: 43,
      name: 'Primary (Copy)',
      status: 'inactive'
    })
    getModelAllowlistCandidates.mockResolvedValue([])
    getUsageSummary.mockResolvedValue([])
    getCapacitySummary.mockResolvedValue([])
    getLiveCapability.mockResolvedValue({ supported: false })
    getGroupCategories.mockResolvedValue({ categories: [], assignments: {}, documentation: { 42: 'banana' } })
    setDocumentation.mockResolvedValue(undefined)
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('opens the tag editor with saved group tags and retains updates when reopened', async () => {
    const tags = [{ name: '快速', description: '说明' }]
    getGroupCategories.mockResolvedValue({ categories: [], assignments: {}, group_tags: { '42': tags } })
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-testid="group-tags"]').trigger('click')
    const modal = wrapper.getComponent(GroupTagsModal)
    expect(modal.props('show')).toBe(true)
    expect(modal.props('group')?.id).toBe(42)
    expect(modal.props('tags')).toEqual(tags)
    const updated = [{ name: '新标签', description: '' }]
    modal.vm.$emit('saved', 42, updated)
    modal.vm.$emit('close')
    await wrapper.get('[data-testid="group-tags"]').trigger('click')
    expect(modal.props('tags')).toEqual(updated)
    wrapper.unmount()
  })

  it('disables the tag editor when configuration could not be loaded', async () => {
    getGroupCategories.mockRejectedValue(new Error('load failed'))
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('[data-testid="group-tags"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it.each([false, true])('creates groups with the selected protocol in simple mode %s', async (simpleMode) => {
    authState.isSimpleMode = simpleMode
    const wrapper = mountView()
    await flushPromises()
    for (const protocol of ['', 'anthropic', 'openai', 'google']) {
      await wrapper.findAll('button').find(button => button.text().includes('admin.groups.createGroup'))!.trigger('click')
      await flushPromises()
      const select = wrapper.getComponent('[data-testid="create-group-required-protocol"]')
      expect(select.props('modelValue')).toBe('')
      expect(select.props('options').map((option: { value: string }) => option.value)).toEqual(['', 'anthropic', 'openai', 'google'])
      select.vm.$emit('update:modelValue', protocol)
      await wrapper.get('#create-group-form input[data-tour="group-form-name"]').setValue('Protocol group')
      await wrapper.get('#create-group-form').trigger('submit')
      await flushPromises()
      expect(adminAPI.groups.create).toHaveBeenLastCalledWith(expect.objectContaining({ required_protocol: protocol }))
    }
    wrapper.unmount()
  })

  it.each([false, true])('loads, changes and clears the saved protocol in simple mode %s', async (simpleMode) => {
    authState.isSimpleMode = simpleMode
    const group = { ...sourceGroup, required_protocol: 'anthropic' }
    listGroups.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    updateGroup.mockResolvedValue(group)
    const wrapper = mountView()
    await flushPromises()
    for (const protocol of ['openai', 'google', '']) {
      await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
      await flushPromises()
      const select = wrapper.getComponent('[data-testid="edit-group-required-protocol"]')
      expect(select.props('modelValue')).toBe('anthropic')
      select.vm.$emit('update:modelValue', protocol)
      await wrapper.get('#edit-group-form').trigger('submit')
      await flushPromises()
      expect(updateGroup).toHaveBeenLastCalledWith(42, expect.objectContaining({ required_protocol: protocol }))
    }
    wrapper.unmount()
  })

  it.each([false, true])('creates and resets blocked client keywords in simple mode %s', async (simpleMode) => {
    authState.isSimpleMode = simpleMode
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text().includes('admin.groups.createGroup'))!.trigger('click')
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('#create-group-blocked-clients').element.value).toBe('')
    await wrapper.get('#create-group-blocked-clients').setValue('Claude, cursor')
    await wrapper.get('input[data-tour="group-form-name"]').setValue('GPT clients')
    await wrapper.get('#create-group-form').trigger('submit')
    await flushPromises()
    expect(adminAPI.groups.create).toHaveBeenLastCalledWith(expect.objectContaining({ blocked_user_agents: 'Claude, cursor' }))
    await wrapper.findAll('button').find(button => button.text().includes('admin.groups.createGroup'))!.trigger('click')
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('#create-group-blocked-clients').element.value).toBe('')
    wrapper.unmount()
  })

  it.each([false, true])('loads, edits and clears blocked clients in simple mode %s', async (simpleMode) => {
    authState.isSimpleMode = simpleMode
    const group = { ...sourceGroup, blocked_user_agents: 'Claude,cursor' }
    listGroups.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    updateGroup.mockResolvedValue(group)
    const wrapper = mountView()
    await flushPromises()
    for (const keywords of ['Claude', '']) {
      await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
      await flushPromises()
      expect(wrapper.get<HTMLInputElement>('#edit-group-blocked-clients').element.value).toBe('Claude,cursor')
      await wrapper.get('#edit-group-blocked-clients').setValue(keywords)
      await wrapper.get('#edit-group-form').trigger('submit')
      await flushPromises()
      expect(updateGroup).toHaveBeenLastCalledWith(42, expect.objectContaining({ blocked_user_agents: keywords }))
    }
    wrapper.unmount()
  })

  it('duplicates the selected group, reports success, and refreshes the list', async () => {
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('[data-testid="group-duplicate"]').trigger('click')
    await flushPromises()

    expect(duplicateGroup).toHaveBeenCalledTimes(1)
    expect(duplicateGroup).toHaveBeenCalledWith(42)
    expect(showSuccess).toHaveBeenCalledWith('admin.groups.duplicateSuccess')
    expect(listGroups).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('edits groups without a documentation field or a documentation binding request', async () => {
    updateGroup.mockResolvedValue(sourceGroup)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()
    expect(wrapper.find('#edit-group-documentation').exists()).toBe(false)
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenCalledWith(42, expect.objectContaining({ name: 'Primary' }))
    expect(setDocumentation).not.toHaveBeenCalled()
    expect(showSuccess).toHaveBeenCalledWith('admin.groups.groupUpdated')
    wrapper.unmount()
  })

  it.each([false, true])('loads and saves group retry when the saved switch is %s', async (enabled) => {
    const group = { ...sourceGroup, account_error_failover_enabled: enabled }
    listGroups.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    updateGroup.mockResolvedValue(group)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()
    const toggle = wrapper.get('[data-testid="edit-group-account-error-failover"]')
    expect(toggle.attributes('aria-checked')).toBe(String(enabled))
    await toggle.trigger('click')
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenCalledWith(42, expect.objectContaining({ account_error_failover_enabled: !enabled }))
    wrapper.unmount()
  })

  it.each([false, true])('defaults new group retries to off and saves in simple mode %s', async (simpleMode) => {
    authState.isSimpleMode = simpleMode
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text().includes('admin.groups.createGroup'))!.trigger('click')
    await flushPromises()
    const toggle = wrapper.get('[data-testid="create-group-account-error-failover"]')
    expect(toggle.attributes('aria-checked')).toBe('false')
    await toggle.trigger('click')
    const form = wrapper.get('#create-group-form')
    await form.get('input[data-tour="group-form-name"]').setValue('Retry group')
    await form.trigger('submit')
    await flushPromises()
    expect(adminAPI.groups.create).toHaveBeenCalledWith(expect.objectContaining({ account_error_failover_enabled: true }))
    wrapper.unmount()
  })

  it.each([false, true])('loads and saves reference sizing when the saved switch is %s', async (enabled) => {
    const group = { ...sourceGroup, allow_image_generation: true, image_auto_size_from_reference: enabled }
    listGroups.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    updateGroup.mockResolvedValue(group)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()
    const checkbox = wrapper.get<HTMLInputElement>('#edit-group-image-auto-size-from-reference')
    expect(checkbox.element.checked).toBe(enabled)
    await checkbox.setValue(!enabled)
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenCalledWith(42, expect.objectContaining({ image_auto_size_from_reference: !enabled }))
    wrapper.unmount()
  })

  it('hides advanced group actions in simple mode', async () => {
    authState.isSimpleMode = true
    const compositeGroup = { ...sourceGroup, platform: 'composite' }
    listGroups.mockResolvedValueOnce({ items: [compositeGroup], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.find('[data-testid="group-duplicate"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="group-composite-routes"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="group-rate-multipliers"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="group-rpm-overrides"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('loads and saves temperature compatibility independently of thinking conversion', async () => {
    const config = { enabled: true, temperature: 1 }
    const group: AdminGroup = { ...sourceGroup, platform: 'anthropic', anthropic_temperature_compat: config }
    listGroups.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    updateGroup.mockResolvedValue(group)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()
    const field = wrapper.findComponent(AnthropicTemperatureCompatField)
    expect(field.props('modelValue')).toEqual(config)
    await field.get('input').setValue('0')
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenCalledWith(42, expect.objectContaining({
      anthropic_temperature_compat: { enabled: true, temperature: 0 },
      anthropic_thinking_compat: { enabled: false, all_models: true, models: [] },
    }))
    expect(config.temperature).toBe(1)
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()
    await wrapper.findComponent(AnthropicTemperatureCompatField).get('button[role=switch]').trigger('click')
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenLastCalledWith(42, expect.objectContaining({ anthropic_temperature_compat: { enabled: false, temperature: 1 } }))
    wrapper.unmount()
  })

  it('loads and saves the requested models for temperature removal', async () => {
    const config = { enabled: true, temperature: 1, remove: true, models: ['client-*'] }
    const group: AdminGroup = { ...sourceGroup, platform: 'anthropic', anthropic_temperature_compat: config }
    listGroups.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    updateGroup.mockResolvedValue(group)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()
    const field = wrapper.findComponent(AnthropicTemperatureCompatField)
    expect((field.get('select').element as HTMLSelectElement).value).toBe('remove')
    expect((field.get('textarea').element as HTMLTextAreaElement).value).toBe('client-*')
    await field.get('textarea').setValue('claude-haiku-*, claude-sonnet-*')
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenCalledWith(42, expect.objectContaining({
      anthropic_temperature_compat: { ...config, models: ['claude-haiku-*', 'claude-sonnet-*'] },
    }))
    expect(config.models).toEqual(['client-*'])
    wrapper.unmount()
  })

  it('validates temperature before creating an Anthropic group', async () => {
    vi.mocked(adminAPI.groups.create).mockResolvedValue({ ...sourceGroup, platform: 'anthropic' })
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'admin.groups.createGroup')!.trigger('click')
    await flushPromises()
    const field = wrapper.findComponent(AnthropicTemperatureCompatField)
    expect(field.props('modelValue')).toEqual({ enabled: false, temperature: 1 })
    await field.get('button[role=switch]').trigger('click')
    await wrapper.get('#create-group-form input[data-tour="group-form-name"]').setValue('Temperature group')
    await field.get('input').setValue('')
    await wrapper.get('#create-group-form').trigger('submit')
    await flushPromises()
    expect(adminAPI.groups.create).not.toHaveBeenCalled()
    await field.get('input').setValue('1')
    await wrapper.get('#create-group-form').trigger('submit')
    await flushPromises()
    expect(adminAPI.groups.create).toHaveBeenCalledWith(expect.objectContaining({ anthropic_temperature_compat: { enabled: true, temperature: 1 } }))
    wrapper.unmount()
  })

  it('loads, edits and saves Anthropic thinking conversion scope', async () => {
    const config = { enabled: true, all_models: false, models: ['claude-sonnet-5-5'] }
    const group: AdminGroup = { ...sourceGroup, platform: 'anthropic', anthropic_thinking_compat: config }
    listGroups.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    updateGroup.mockResolvedValue(group)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()
    const field = wrapper.findComponent(AnthropicThinkingCompatField)
    expect(field.props('modelValue')).toEqual(config)
    await field.get('textarea').setValue('claude-sonnet-*\nclaude-opus-*')
    await flushPromises()
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenCalledWith(42, expect.objectContaining({
      anthropic_thinking_compat: { enabled: true, all_models: false, models: ['claude-sonnet-*', 'claude-opus-*'] },
    }))
    expect(config.models).toEqual(['claude-sonnet-5-5'])
    wrapper.unmount()
  })

  it('creates an Anthropic group with conversion enabled for all models', async () => {
    vi.mocked(adminAPI.groups.create).mockResolvedValue(sourceGroup)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'admin.groups.createGroup')!.trigger('click')
    await flushPromises()
    const field = wrapper.findComponent(AnthropicThinkingCompatField)
    expect(field.exists()).toBe(true)
    expect(field.props('modelValue')).toEqual({ enabled: false, all_models: true, models: [] })
    await field.get('button[role=switch]').trigger('click')
    await wrapper.get('#create-group-form input[data-tour="group-form-name"]').setValue('Thinking group')
    await wrapper.get('#create-group-form').trigger('submit')
    await flushPromises()
    expect(adminAPI.groups.create).toHaveBeenCalledWith(expect.objectContaining({
      anthropic_thinking_compat: { enabled: true, all_models: true, models: [] },
    }))
    wrapper.unmount()
  })

  it('preserves legacy Anthropic groups as conversion disabled', async () => {
    const group: AdminGroup = { ...sourceGroup, platform: 'anthropic' }
    listGroups.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    updateGroup.mockResolvedValue(group)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()
    expect(wrapper.findComponent(AnthropicThinkingCompatField).props('modelValue').enabled).toBe(false)
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenCalledWith(42, expect.objectContaining({ anthropic_thinking_compat: { enabled: false, all_models: true, models: [] } }))
    wrapper.unmount()
  })

  it('ignores repeated clicks while the duplicate request is in flight', async () => {
    let resolveDuplicate!: (value: AdminGroup) => void
    duplicateGroup.mockImplementationOnce(
      () => new Promise<AdminGroup>((resolve) => { resolveDuplicate = resolve })
    )
    const wrapper = mountView()
    await flushPromises()

    const button = wrapper.get('[data-testid="group-duplicate"]')
    void button.trigger('click')
    void button.trigger('click')
    await wrapper.vm.$nextTick()

    expect(duplicateGroup).toHaveBeenCalledTimes(1)
    expect(button.attributes('disabled')).toBeDefined()
    expect(button.attributes('title')).toBe('admin.groups.duplicating')

    resolveDuplicate({ ...sourceGroup, id: 43, name: 'Primary (Copy)', status: 'inactive' })
    await flushPromises()
    expect(wrapper.get('[data-testid="group-duplicate"]').attributes('disabled')).toBeUndefined()
    wrapper.unmount()
  })

  it('shows the API error and restores the action when duplication fails', async () => {
    duplicateGroup.mockRejectedValueOnce(new Error('duplicate failed'))
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('[data-testid="group-duplicate"]').trigger('click')
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('duplicate failed')
    expect(wrapper.get('[data-testid="group-duplicate"]').attributes('disabled')).toBeUndefined()
    wrapper.unmount()
  })

  it('does not report a successful duplicate as failed when the refresh fails', async () => {
    listGroups
      .mockResolvedValueOnce({
        items: [sourceGroup],
        total: 1,
        page: 1,
        page_size: 20,
        pages: 1
      })
      .mockRejectedValueOnce(new Error('refresh failed'))
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('[data-testid="group-duplicate"]').trigger('click')
    await flushPromises()

    expect(showSuccess).toHaveBeenCalledWith('admin.groups.duplicateSuccess')
    expect(showError).toHaveBeenCalledWith('admin.groups.failedToLoad')
    expect(showError).not.toHaveBeenCalledWith('admin.groups.duplicateFailed')
    wrapper.unmount()
  })

  it('shows the standardized API message when updating a group fails', async () => {
    updateGroup.mockRejectedValueOnce({
      status: 409,
      code: 409,
      message: 'group name already exists',
      reason: 'GROUP_EXISTS'
    })
    const wrapper = mountView()
    await flushPromises()

    const editButton = wrapper.findAll('button').find((button) => button.text() === 'common.edit')
    expect(editButton).toBeTruthy()
    await editButton!.trigger('click')
    await flushPromises()
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()

    expect(updateGroup).toHaveBeenCalledTimes(1)
    expect(showError).toHaveBeenCalledWith('group name already exists')
    wrapper.unmount()
  })

  it('edits Gemini Google Search per-call pricing and sends the per-1000 API value', async () => {
    const group = { ...sourceGroup, platform: 'gemini', search_price_per_1k: 19.6, rate_multiplier: 1.75 }
    listGroups.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    updateGroup.mockResolvedValue(group)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()
    const price = wrapper.get<HTMLInputElement>('[data-testid="edit-google-search-price"]')
    expect(price.element.value).toBe('0.019600')
    expect(wrapper.text()).toContain('$0.034300')
    await price.setValue('0.02')
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenCalledWith(42, expect.objectContaining({ search_price_per_1k: 20 }))
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="edit-google-search-price"]').setValue('')
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenLastCalledWith(42, expect.objectContaining({ search_price_per_1k: -1 }))
    wrapper.unmount()
  })

  it('loads, edits, and saves custom reasoning multipliers for group pricing', async () => {
    const group = {
      ...sourceGroup,
      model_pricing: [{
        platform: 'openai', models: ['example-model'], billing_mode: 'token',
        input_price: 3e-6, output_price: 15e-6, cache_write_price: null, cache_read_price: null,
        image_input_price: null, image_output_price: null, per_request_price: null,
        reasoning_effort_multipliers: { high: 1.5, max: 3 }, intervals: [], time_pricing: null,
      }],
    }
    listGroups.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    updateGroup.mockResolvedValue(group)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()

    expect(wrapper.get<HTMLInputElement>('[data-reasoning-effort="high"]').element.value).toBe('1.5')
    await wrapper.get('[data-reasoning-effort="high"]').setValue('0.5')
    await wrapper.get('[data-reasoning-effort="max"]').setValue('')
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenCalledWith(42, expect.objectContaining({
      model_pricing: [expect.objectContaining({ reasoning_effort_multipliers: { high: 0.5 } })],
    }))
    wrapper.unmount()
  })

  it('blocks saving an invalid group reasoning multiplier and allows clearing it', async () => {
    const group = {
      ...sourceGroup,
      model_pricing: [{
        platform: 'openai', models: ['example-model'], billing_mode: 'token',
        input_price: 3e-6, output_price: 15e-6, cache_write_price: null, cache_read_price: null,
        image_input_price: null, image_output_price: null, per_request_price: null,
        reasoning_effort_multipliers: { high: 1.5 }, intervals: [], time_pricing: null,
      }],
    }
    listGroups.mockResolvedValue({ items: [group], total: 1, page: 1, page_size: 20, pages: 1 })
    updateGroup.mockResolvedValue(group)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'common.edit')!.trigger('click')
    await flushPromises()

    await wrapper.get('[data-reasoning-effort="high"]').setValue('0')
    await wrapper.get('#edit-group-form').trigger('submit')
    expect(updateGroup).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith(expect.stringContaining('reasoningEffortMultiplierPositive'))

    await wrapper.get('[data-testid="reasoning-effort-multipliers"] button').trigger('click')
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(updateGroup).toHaveBeenCalledWith(42, expect.objectContaining({
      model_pricing: [expect.objectContaining({ reasoning_effort_multipliers: null })],
    }))
    wrapper.unmount()
  })

  it('updates manifest controls immediately and submits the displayed selection', async () => {
    vi.useFakeTimers()
    vi.mocked(adminAPI.accounts.list).mockResolvedValue({
      items: [{ id: 5, name: 'Manifest account' }]
    } as never)
    updateGroup.mockResolvedValue(sourceGroup)
    const wrapper = mountView()
    try {
      await flushPromises()
      const editButton = wrapper.findAll('button').find((button) => button.text() === 'common.edit')!
      await editButton.trigger('click')
      await flushPromises()

      const toggle = wrapper.get('[data-testid="codex-manifest-toggle"]')
      await toggle.trigger('click')
      expect(toggle.attributes('aria-checked')).toBe('true')
      const search = wrapper.get('[data-testid="codex-manifest-search"]')
      await search.trigger('focus')
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()
      expect(adminAPI.accounts.list).toHaveBeenCalledWith(
        1, 20, { search: '', platform: 'openai', group: '42' }, expect.anything()
      )
      await wrapper.get('[data-testid="codex-manifest-dropdown"] button').trigger('click')
      expect(wrapper.get('[data-testid="codex-manifest-selected-tags"]').text()).toContain('Manifest account')

      await wrapper.get('[aria-label="remove account 5"]').trigger('click')
      expect(wrapper.find('[data-testid="codex-manifest-selected-tags"]').exists()).toBe(false)
      await wrapper.get('#edit-group-form').trigger('submit')
      expect(updateGroup).not.toHaveBeenCalled()
      expect(wrapper.find('[data-testid="codex-manifest-validation-error"]').exists()).toBe(true)

      await search.trigger('focus')
      await wrapper.get('[data-testid="codex-manifest-dropdown"] button').trigger('click')
      expect(wrapper.get('[data-testid="codex-manifest-selected-tags"]').text()).toContain('Manifest account')
      const fallback = wrapper.get('[data-testid="codex-manifest-fallback-toggle"]')
      await fallback.trigger('click')
      expect(fallback.attributes('aria-checked')).toBe('true')
      await fallback.trigger('click')
      expect(fallback.attributes('aria-checked')).toBe('false')
      await fallback.trigger('click')

      await toggle.trigger('click')
      expect(wrapper.find('[data-testid="codex-manifest-search"]').exists()).toBe(false)
      await toggle.trigger('click')
      expect(wrapper.get('[data-testid="codex-manifest-selected-tags"]').text()).toContain('Manifest account')
      await wrapper.get('#edit-group-form').trigger('submit')
      await flushPromises()
      expect(updateGroup).toHaveBeenCalledWith(42, expect.objectContaining({
        codex_models_manifest_config: {
          enabled: true, account_ids: [5], fallback_to_scheduler: true, keep_hidden_auto_modes: false
        }
      }))

      // Reopening reads the saved group afresh, without retaining the prior draft.
      await editButton.trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="codex-manifest-toggle"]').attributes('aria-checked')).toBe('false')
      expect(wrapper.find('[data-testid="codex-manifest-search"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
      vi.useRealTimers()
    }
  })

})
