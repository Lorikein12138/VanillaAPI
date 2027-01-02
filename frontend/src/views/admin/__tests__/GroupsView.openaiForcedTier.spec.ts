import { defineComponent, h } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia } from "pinia";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { GROUP_PLATFORM_OPTIONS } from "@/constants/platforms";
import type { AdminGroup } from "@/types";
import GroupsView from "@/views/admin/GroupsView.vue";
import ImageUpload from "@/components/common/ImageUpload.vue";

const {
  listGroups,
  getAllIncludingInactive,
  getDisplayPlatformIcons,
  getModelAllowlistCandidates,
  getUsageSummary,
  getCapacitySummary,
  getLiveCapability,
  createGroup,
  updateGroup,
} = vi.hoisted(() => ({
  listGroups: vi.fn(),
  getDisplayPlatformIcons: vi.fn(),
  getAllIncludingInactive: vi.fn(),
  getModelAllowlistCandidates: vi.fn(),
  getUsageSummary: vi.fn(),
  getCapacitySummary: vi.fn(),
  getLiveCapability: vi.fn(),
  createGroup: vi.fn(),
  updateGroup: vi.fn(),
}));

vi.mock("@/api/admin", () => ({
  adminAPI: {
    groups: {
      list: listGroups,
      getAll: vi.fn(),
      getAllIncludingInactive,
      getDisplayPlatformIcons,
      getModelAllowlistCandidates,
      getUsageSummary,
      getCapacitySummary,
      getLiveCapability,
      create: createGroup,
      update: updateGroup,
      delete: vi.fn(),
      duplicate: vi.fn(),
      updateSortOrder: vi.fn(),
    },
    accounts: {
      list: vi.fn(),
      getById: vi.fn(),
    },
  },
}));

vi.mock("@/stores/app", () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
  }),
}));

vi.mock("@/stores/onboarding", () => ({
  useOnboardingStore: () => ({
    isCurrentStep: vi.fn(() => false),
    nextStep: vi.fn(),
  }),
}));

vi.mock("vue-i18n", async () => {
  const actual = await vi.importActual<typeof import("vue-i18n")>("vue-i18n");
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  };
});

const sourceGroup = {
  id: 42,
  name: "OpenAI",
  description: null,
  platform: "openai",
  rate_multiplier: 1,
  rpm_limit: 0,
  is_exclusive: false,
  status: "active",
  subscription_type: "standard",
  daily_limit_usd: null,
  weekly_limit_usd: null,
  monthly_limit_usd: null,
  long_context_pricing_enabled: true,
  force_openai_fast: false,
  force_openai_ultrafast: false,
  free_openai_fast: false,
  model_pricing: [],
  profit_control_enabled: false,
  profit_min_margin: 0,
  profit_safety_buffer: 0,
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
  search_price_per_1k: null,
  audio_realtime_price_per_min: null,
  audio_tts_price_per_million_chars: null,
  audio_stt_price_per_hour: null,
  peak_rate_enabled: false,
  peak_start: "",
  peak_end: "",
  peak_rate_multiplier: 1,
  claude_code_only: false,
  fallback_group_id: null,
  fallback_group_id_on_invalid_request: null,
  allow_messages_dispatch: false,
  allow_live: false,
  require_oauth_only: false,
  require_privacy_set: false,
  created_at: "2026-09-05T00:00:00Z",
  updated_at: "2026-09-05T00:00:00Z",
  model_routing: null,
  model_routing_enabled: false,
  mcp_xml_inject: true,
  supported_model_scopes: [],
  account_count: 1,
  active_account_count: 1,
  rate_limited_account_count: 0,
  models_list_config: undefined,
  codex_models_manifest_config: {
    enabled: false,
    account_ids: [],
    fallback_to_scheduler: false,
  },
  sort_order: 10,
} satisfies AdminGroup;

const AppLayoutStub = defineComponent({
  template: "<main><slot /></main>",
});

const TablePageLayoutStub = defineComponent({
  template: '<section><slot name="filters" /><slot name="table" /><slot name="pagination" /></section>',
});

const DataTableStub = defineComponent({
  props: {
    data: { type: Array, default: () => [] },
  },
  template: '<div><div v-if="data.length"><slot name="cell-actions" :row="data[0]" /></div></div>',
});

const BaseDialogStub = defineComponent({
  props: {
    show: { type: Boolean, default: false },
  },
  template: '<div v-if="show"><slot /><slot name="footer" /></div>',
});

// 表单提交前会调用这些子组件的 validate()，自动桩不提供该方法。
const ValidatingFieldStub = defineComponent({
  setup(_, { expose }) {
    expose({ validate: () => true, resetValidation: () => undefined });
    return () => h("div");
  },
});

const mountView = () =>
  mount(GroupsView, {
    global: {
      plugins: [createPinia()],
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
        ReasoningEffortPolicyFields: ValidatingFieldStub,
        CodexManifestAccountsField: ValidatingFieldStub,
        PricingEntryCard: true,
        VueDraggable: true,
      },
    },
  });

const openEditDialog = async (group: AdminGroup) => {
  listGroups.mockResolvedValue({
    items: [group],
    total: 1,
    page: 1,
    page_size: 20,
    pages: 1,
  });
  const wrapper = mountView();
  await flushPromises();
  const editButton = wrapper
    .findAll("button")
    .find((button) => button.text().includes("common.edit"));
  expect(editButton).toBeTruthy();
  await editButton!.trigger("click");
  await flushPromises();
  return wrapper;
};

const toggle = (
  wrapper: ReturnType<typeof mountView>,
  name: "fast" | "ultrafast",
) => wrapper.get(`[data-testid="edit-force-openai-${name}"]`);

const isOn = (wrapper: ReturnType<typeof mountView>, name: "fast" | "ultrafast") =>
  toggle(wrapper, name).attributes("aria-checked") === "true";

const submit = async (wrapper: ReturnType<typeof mountView>) => {
  await wrapper.get("#edit-group-form").trigger("submit");
  await flushPromises();
  expect(updateGroup).toHaveBeenCalledTimes(1);
  expect(updateGroup.mock.calls[0][0]).toBe(sourceGroup.id);
  return updateGroup.mock.calls[0][1];
};

describe("GroupsView group settings", () => {
  beforeEach(() => {
    localStorage.clear();
    listGroups.mockReset();
    getAllIncludingInactive.mockReset().mockResolvedValue([]);
    getDisplayPlatformIcons.mockReset().mockResolvedValue({});
    getModelAllowlistCandidates.mockReset();
    getUsageSummary.mockReset();
    getCapacitySummary.mockReset();
    getLiveCapability.mockReset();
    createGroup.mockReset();
    updateGroup.mockReset();

    getModelAllowlistCandidates.mockResolvedValue([]);
    getUsageSummary.mockResolvedValue([]);
    getCapacitySummary.mockResolvedValue([]);
    getLiveCapability.mockResolvedValue({ supported: false });
    updateGroup.mockResolvedValue({});
  });

  it('loads the catalog source and submits an explicit channel selection', async () => {
    const wrapper = await openEditDialog({ ...sourceGroup, model_plaza_original_price_source: 'catalog' });
    const select = wrapper.findAllComponents({ name: 'Select' }).find(
      component => component.attributes('id') === 'edit-group-model-plaza-price-source',
    )!;
    expect(select.props('modelValue')).toBe('catalog');
    expect(select.props('options').map((option: { value: string }) => option.value)).toEqual(['channel', 'catalog']);
    select.vm.$emit('update:modelValue', 'channel');
    await wrapper.vm.$nextTick();
    expect(await submit(wrapper)).toMatchObject({ model_plaza_original_price_source: 'channel' });
    wrapper.unmount();
  });

  it.each(["domestic", "other"] as const)("preserves the loaded legacy %s display category", async (legacy) => {
    const wrapper = await openEditDialog({ ...sourceGroup, display_category: legacy });
    const select = wrapper.findAllComponents({ name: "Select" }).find(
      (component) => component.attributes("id") === "edit-group-display-category",
    )!;
    const options = select.props("options").map((option: { value: string }) => option.value);
    expect(options).not.toContain(legacy);
    expect(options).toContain("deepseek");
    expect(options).toContain("composite");
    expect(options).not.toContain(legacy === "domestic" ? "other" : "domestic");
    expect(select.props("modelValue")).toBe("");
    expect(wrapper.get("#edit-group-display-category-legacy").text()).toBe("admin.groups.form.displayCategoryLegacy");
    expect(await submit(wrapper)).not.toHaveProperty("display_category");
    wrapper.unmount();
  });

  it("clears a legacy display platform when automatic is explicitly selected", async () => {
    const wrapper = await openEditDialog({ ...sourceGroup, display_category: "domestic" });
    const select = wrapper.findAllComponents({ name: "Select" }).find(
      (component) => component.attributes("id") === "edit-group-display-category",
    )!;
    select.vm.$emit("update:modelValue", "");
    await wrapper.vm.$nextTick();
    expect(wrapper.find("#edit-group-display-category-legacy").exists()).toBe(false);
    expect(await submit(wrapper)).toMatchObject({ display_category: "" });
    wrapper.unmount();
  });

  const icon = "data:image/webp;base64,UklGRhoAAABXRUJQVlA4TA0AAAAvH8AHEAcQERGIiP4HAA==";

  it("submits a new custom icon only on group creation", async () => {
    listGroups.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 1 });
    createGroup.mockResolvedValue({});
    const wrapper = mountView();
    await flushPromises();
    await wrapper.get('[data-tour="groups-create-btn"]').trigger("click");
    await wrapper.get('input[data-tour="group-form-name"]').setValue("Relay");
    expect(wrapper.findComponent(ImageUpload).exists()).toBe(false);
    await wrapper.get('[data-testid="create-group-display-category-add"]').trigger("click");
    await wrapper.get('[data-testid="create-group-display-category-name"]').setValue("  Qwen ");
    await wrapper.get('[data-testid="create-group-display-category-confirm"]').trigger("click");
    wrapper.getComponent(ImageUpload).vm.$emit("update:modelValue", icon);
    await wrapper.vm.$nextTick();
    expect(createGroup).not.toHaveBeenCalled();
    await wrapper.get("#create-group-form").trigger("submit");
    await flushPromises();
    expect(createGroup).toHaveBeenCalledWith(expect.objectContaining({
      display_category: "custom:Qwen", display_platform_icon: icon,
    }));
    wrapper.unmount();
  });

  it.each([undefined, "", icon])("preserves tri-state shared icon edits (%s)", async (change) => {
    const current = "data:image/png;base64,iVBORw0KGgo=";
    getDisplayPlatformIcons.mockResolvedValue({ "custom:qwen": current });
    const wrapper = await openEditDialog({ ...sourceGroup, display_category: "custom:QWEN" });
    const upload = wrapper.getComponent(ImageUpload);
    expect(upload.props("modelValue")).toBe(current);
    if (change !== undefined) upload.vm.$emit("update:modelValue", change);
    await wrapper.vm.$nextTick();
    const payload = await submit(wrapper);
    if (change === undefined) {
      expect(payload).not.toHaveProperty("display_platform_icon");
      expect(payload).not.toHaveProperty("display_category");
    } else {
      expect(payload).toMatchObject({ display_platform_icon: change, display_category: "custom:QWEN" });
    }
    wrapper.unmount();
  });

  it("drops drafts on cancellation and ignores an unavailable icon endpoint", async () => {
    getAllIncludingInactive.mockResolvedValue([{ ...sourceGroup, display_category: "custom:Relay" }]);
    getDisplayPlatformIcons.mockRejectedValue(new Error("unavailable"));
    const wrapper = await openEditDialog({ ...sourceGroup, display_category: "custom:Qwen" });
    wrapper.getComponent(ImageUpload).vm.$emit("update:modelValue", icon);
    await wrapper.findAll("button").find(button => button.text() === "common.cancel")!.trigger("click");
    await wrapper.findAll("button").find(button => button.text().includes("common.edit"))!.trigger("click");
    await flushPromises();
    expect(wrapper.getComponent(ImageUpload).props("modelValue")).toBe("");
    const select = wrapper.findAllComponents({ name: "Select" }).find(
      (component) => component.attributes("id") === "edit-group-display-category",
    )!;
    wrapper.getComponent(ImageUpload).vm.$emit("update:modelValue", icon);
    select.vm.$emit("update:modelValue", "custom:Relay");
    await wrapper.vm.$nextTick();
    expect(wrapper.getComponent(ImageUpload).props("modelValue")).toBe("");
    const payload = await submit(wrapper);
    expect(payload).toMatchObject({ display_category: "custom:Relay" });
    expect(payload).not.toHaveProperty("display_platform_icon");
    wrapper.unmount();
  });

  it("blocks submit while an icon is being read", async () => {
    const wrapper = await openEditDialog({ ...sourceGroup, display_category: "custom:Qwen" });
    wrapper.getComponent(ImageUpload).vm.$emit("pending", true);
    await wrapper.vm.$nextTick();
    await wrapper.get("#edit-group-form").trigger("submit");
    expect(updateGroup).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it("reuses saved custom platforms from inactive groups and adds a new one inline", async () => {
    getAllIncludingInactive.mockResolvedValue([
      { ...sourceGroup, id: 71, status: "inactive", display_category: "custom:Qwen" },
      { ...sourceGroup, id: 72, display_category: "custom:QWEN" },
    ]);
    const wrapper = await openEditDialog(sourceGroup);
    const select = wrapper.findAllComponents({ name: "Select" }).find(
      (component) => component.attributes("id") === "edit-group-display-category",
    )!;
    expect(select.props("options").filter((option: { value: string }) => option.value.startsWith("custom:"))).toEqual([
      { value: "custom:Qwen", label: "Qwen" },
    ]);
    await wrapper.get('[data-testid="edit-group-display-category-add"]').trigger("click");
    await wrapper.get('[data-testid="edit-group-display-category-name"]').setValue("  小米 MiMo  ");
    await wrapper.get('[data-testid="edit-group-display-category-confirm"]').trigger("click");
    expect(await submit(wrapper)).toMatchObject({ display_category: "custom:小米 MiMo" });
    wrapper.unmount();
  });

  it("keeps the input open while an IME accepts or cancels a composition", async () => {
    const wrapper = await openEditDialog(sourceGroup);
    await wrapper.get('[data-testid="edit-group-display-category-add"]').trigger("click");
    const input = wrapper.get('[data-testid="edit-group-display-category-name"]');
    await input.setValue("多模型");
    const enter = new KeyboardEvent("keydown", { key: "Enter", isComposing: true, cancelable: true, bubbles: true });
    input.element.dispatchEvent(enter);
    await wrapper.vm.$nextTick();
    expect(enter.defaultPrevented).toBe(false);
    expect(wrapper.find('[data-testid="edit-group-display-category-name"]').exists()).toBe(true);

    const bubbled = vi.fn();
    const form = wrapper.get("#edit-group-form").element;
    form.addEventListener("keydown", bubbled);
    try {
      input.element.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", isComposing: true, bubbles: true }));
      await wrapper.vm.$nextTick();
      expect(wrapper.find('[data-testid="edit-group-display-category-name"]').exists()).toBe(true);
      expect(bubbled).not.toHaveBeenCalled();
    } finally {
      form.removeEventListener("keydown", bubbled);
    }

    await input.trigger("keydown", { key: "Enter" });
    expect(await submit(wrapper)).toMatchObject({ display_category: "custom:多模型" });
    wrapper.unmount();
  });

  it("validates the inline name and selects the matching built-in platform", async () => {
    const wrapper = await openEditDialog(sourceGroup);
    const select = wrapper.findAllComponents({ name: "Select" }).find(
      (component) => component.attributes("id") === "edit-group-display-category",
    )!;
    await wrapper.get('[data-testid="edit-group-display-category-add"]').trigger("click");
    const input = wrapper.get('[data-testid="edit-group-display-category-name"]');
    const confirm = wrapper.get('[data-testid="edit-group-display-category-confirm"]');
    await input.setValue("界".repeat(49));
    await confirm.trigger("click");
    expect(input.attributes("aria-invalid")).toBe("true");
    expect(select.props("modelValue")).toBe("");

    await input.setValue("  oLLAma cLOUD  ");
    await confirm.trigger("click");
    expect(select.props("modelValue")).toBe("ollama_cloud");
    expect(await submit(wrapper)).toMatchObject({ display_category: "ollama_cloud" });
    wrapper.unmount();
  });

  it("creates a group with a display platform independent of its connection platform", async () => {
    listGroups.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 1 });
    createGroup.mockResolvedValue({});
    const wrapper = mountView();
    await flushPromises();
    await wrapper.get('[data-tour="groups-create-btn"]').trigger("click");
    await wrapper.get('input[data-tour="group-form-name"]').setValue("Compatible DeepSeek");
    const selects = wrapper.findAllComponents({ name: "Select" });
    const platform = selects.find(
      (component) => component.attributes("data-tour") === "group-form-platform",
    )!;
    const category = selects.find(
      (component) => component.attributes("id") === "create-group-display-category",
    )!;
    expect(category.props("options").map((option: { value: string }) => option.value)).toEqual([
      "", ...GROUP_PLATFORM_OPTIONS.map((option) => option.value),
    ]);
    expect(category.props("modelValue")).toBe("");
    platform.vm.$emit("update:modelValue", "openai");
    category.vm.$emit("update:modelValue", "deepseek");
    await wrapper.get("#create-group-form").trigger("submit");
    await flushPromises();
    expect(createGroup).toHaveBeenCalledOnce();
    expect(createGroup).toHaveBeenCalledWith(expect.objectContaining({
      platform: "openai",
      display_category: "deepseek",
    }));
    wrapper.unmount();
  });

  describe("profit control", () => {
    const enabled = (wrapper: ReturnType<typeof mountView>) =>
      wrapper.findAll("label")
        .find((label) => label.text() === "admin.groups.profitControl.enable")!
        .get<HTMLInputElement>('input[type="checkbox"]');
    const margin = (wrapper: ReturnType<typeof mountView>) =>
      wrapper.get<HTMLInputElement>('input[title="admin.groups.profitControl.minMarginHint"]');
    const buffer = (wrapper: ReturnType<typeof mountView>) =>
      wrapper.get<HTMLInputElement>('input[title="admin.groups.profitControl.safetyBufferHint"]');

    it("preserves the settings across connection platforms and creates a DeepSeek group", async () => {
      listGroups.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 1 });
      createGroup.mockResolvedValue({});
      const wrapper = mountView();
      await flushPromises();
      await wrapper.get('[data-tour="groups-create-btn"]').trigger("click");
      await wrapper.get('input[data-tour="group-form-name"]').setValue("DeepSeek");
      const platform = wrapper.findAllComponents({ name: "Select" }).find(
        (component) => component.attributes("data-tour") === "group-form-platform",
      )!;
      await enabled(wrapper).setValue(true);
      await margin(wrapper).setValue("33.33");
      await buffer(wrapper).setValue("1.25");
      for (const value of ["kimi", "zhipu", "minimax", "composite", "deepseek"]) {
        platform.vm.$emit("update:modelValue", value);
        await flushPromises();
        expect(enabled(wrapper).element.checked).toBe(true);
        expect(margin(wrapper).element.value).toBe("33.33");
        expect(buffer(wrapper).element.value).toBe("1.25");
      }
      expect(margin(wrapper).element.checkValidity()).toBe(true);
      expect(buffer(wrapper).element.checkValidity()).toBe(true);
      await wrapper.get("#create-group-form").trigger("submit");
      await flushPromises();
      expect(createGroup).toHaveBeenCalledWith(expect.objectContaining({
        platform: "deepseek",
        profit_control_enabled: true,
        profit_min_margin: 0.3333,
        profit_safety_buffer: 0.0125,
      }));
      wrapper.unmount();
    });

    it("enables profit control on an existing composite group", async () => {
      const wrapper = await openEditDialog({ ...sourceGroup, platform: "composite" });
      expect(enabled(wrapper).element.checked).toBe(false);
      await enabled(wrapper).setValue(true);
      await margin(wrapper).setValue("15");
      await buffer(wrapper).setValue("0.5");
      expect(await submit(wrapper)).toMatchObject({
        platform: "composite",
        profit_control_enabled: true,
        profit_min_margin: 0.15,
        profit_safety_buffer: 0.005,
      });
      wrapper.unmount();
    });

    it.each(["deepseek", "zhipu", "kimi", "minimax", "composite", "future-provider"])(
      "reopens %s with stored percentages and saves break-even settings",
      async (platform) => {
        const group = {
          ...sourceGroup,
          platform,
          profit_control_enabled: true,
          profit_min_margin: 0.3333,
          profit_safety_buffer: 0.0125,
        };
        const wrapper = await openEditDialog(group);
        expect(enabled(wrapper).element.checked).toBe(true);
        expect(margin(wrapper).element.value).toBe("33.33");
        expect(buffer(wrapper).element.value).toBe("1.25");
        expect(margin(wrapper).element.checkValidity()).toBe(true);
        expect(buffer(wrapper).element.checkValidity()).toBe(true);
        await margin(wrapper).setValue("99.99");
        await wrapper.get("#edit-group-form").trigger("submit");
        await flushPromises();
        expect(updateGroup).not.toHaveBeenCalled();

        await margin(wrapper).setValue("0");
        await buffer(wrapper).setValue("0");
        const saved = { ...group, profit_min_margin: 0, profit_safety_buffer: 0 };
        listGroups.mockResolvedValue({ items: [saved], total: 1, page: 1, page_size: 20, pages: 1 });
        expect(await submit(wrapper)).toMatchObject({
          platform,
          profit_control_enabled: true,
          profit_min_margin: 0,
          profit_safety_buffer: 0,
        });
        await wrapper.findAll("button").find(button => button.text().includes("common.edit"))!.trigger("click");
        await flushPromises();
        expect(enabled(wrapper).element.checked).toBe(true);
        expect(margin(wrapper).element.value).toBe("0");
        expect(buffer(wrapper).element.value).toBe("0");
        wrapper.unmount();
      },
    );
  });

  it("shows both switches off for a group that follows the client", async () => {
    const wrapper = await openEditDialog(sourceGroup);

    expect(isOn(wrapper, "fast")).toBe(false);
    expect(isOn(wrapper, "ultrafast")).toBe(false);

    wrapper.unmount();
  });

  it.each([
    [{ force_openai_fast: true, force_openai_ultrafast: false }],
    [{ force_openai_fast: false, force_openai_ultrafast: true }],
    [{ force_openai_fast: true, force_openai_ultrafast: true }],
  ])("loads and resaves the stored flags %o unchanged", async (flags) => {
    const wrapper = await openEditDialog({ ...sourceGroup, ...flags });

    expect(isOn(wrapper, "fast")).toBe(flags.force_openai_fast);
    expect(isOn(wrapper, "ultrafast")).toBe(flags.force_openai_ultrafast);
    expect(await submit(wrapper)).toMatchObject(flags);

    wrapper.unmount();
  });

  it("turning on Ultra Fast keeps Force Fast as the fallback for other models", async () => {
    const wrapper = await openEditDialog({
      ...sourceGroup,
      force_openai_fast: true,
    });

    await toggle(wrapper, "ultrafast").trigger("click");
    expect(isOn(wrapper, "fast")).toBe(true);
    expect(isOn(wrapper, "ultrafast")).toBe(true);

    expect(await submit(wrapper)).toMatchObject({
      force_openai_fast: true,
      force_openai_ultrafast: true,
    });

    wrapper.unmount();
  });

  it("the two switches toggle independently", async () => {
    const wrapper = await openEditDialog({
      ...sourceGroup,
      force_openai_fast: true,
      force_openai_ultrafast: true,
    });

    await toggle(wrapper, "fast").trigger("click");
    expect(isOn(wrapper, "fast")).toBe(false);
    expect(isOn(wrapper, "ultrafast")).toBe(true);

    expect(await submit(wrapper)).toMatchObject({
      force_openai_fast: false,
      force_openai_ultrafast: true,
    });

    wrapper.unmount();
  });

  it("clears both flags when both switches are turned off", async () => {
    const wrapper = await openEditDialog({
      ...sourceGroup,
      force_openai_fast: true,
      force_openai_ultrafast: true,
    });

    await toggle(wrapper, "fast").trigger("click");
    await toggle(wrapper, "ultrafast").trigger("click");

    expect(await submit(wrapper)).toMatchObject({
      force_openai_fast: false,
      force_openai_ultrafast: false,
    });

    wrapper.unmount();
  });
});
