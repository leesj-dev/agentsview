<script lang="ts">
  import { m } from "../../i18n/index.js";
  import {
    SUPPORTED_LOCALES,
    chooseInitialLocale,
    getLocale,
    setLocale,
    type SupportedLocale,
  } from "../../i18n/index.js";
  import Select, { type SelectOption } from "../ui/Select.svelte";

  let { beforeChange }: { beforeChange?: () => void } = $props();

  function currentLocale(): SupportedLocale {
    return chooseInitialLocale();
  }

  let selectedLocale = $state<SupportedLocale>(currentLocale());

  const localeOptions: SelectOption[] = $derived([
    {
      value: "en",
      label: m.settings_language_english(),
    },
    {
      value: "zh-CN",
      label: m.settings_language_simplified_chinese(),
    },
    {
      value: "zh-TW",
      label: m.settings_language_traditional_chinese(),
    },
    {
      value: "ko",
      label: m.settings_language_korean(),
    },
    {
      value: "fr",
      label: m.settings_language_french(),
    },
    {
      value: "ja",
      label: m.settings_language_japanese(),
    },
    {
      value: "az",
      label: m.settings_language_azerbaijani(),
    },
    {
      value: "es",
      label: m.settings_language_spanish(),
    },
  ]);

  function handleLocaleSelect(value: string) {
    if (!SUPPORTED_LOCALES.includes(value as SupportedLocale)) return;
    const locale = value as SupportedLocale;
    if (locale !== getLocale()) beforeChange?.();
    selectedLocale = locale;
    setLocale(locale);
  }
</script>

<div class="setting-row">
  <span class="setting-label">{m.settings_language_label()}</span>
  <Select
    options={localeOptions}
    value={selectedLocale}
    label={m.settings_language_label()}
    onchange={handleLocaleSelect}
  />
</div>
