<script setup lang="ts">
import { computed, onUnmounted, ref, toRef } from 'vue';

import { EditorContent } from '@tiptap/vue-3';
import { Button, Input, Modal, Select, Switch } from 'ant-design-vue';
import { marked } from 'marked';

import { $t } from '#/locales';

import { useEditorModals } from './composables/useEditorModals';
import { useTiptapEditor } from './composables/useTiptapEditor';
import { useToolbarActions } from './composables/useToolbarActions';
import { languages } from './constants';
import TiptapStatusBar from './TiptapStatusBar.vue';
import TiptapToolbar from './TiptapToolbar.vue';

interface Props {
  modelValue: string;
  height?: number | string;
  disabled?: boolean;
  placeholder?: string;
  config?: Record<string, any>;
  showToolbar?: boolean;
  showStatusBar?: boolean;
  uploadImage?: (file: File) => Promise<string>;
  fullHeight?: boolean;
}

const props = withDefaults(defineProps<Props>(), {
  height: 500,
  disabled: false,
  // 文案在使用处取：默认值求值时语言包还没加载。
  placeholder: '',
  config: () => ({}),
  showToolbar: true,
  showStatusBar: true,
  uploadImage: undefined,
  fullHeight: true,
});

const emit = defineEmits<{
  (e: 'change', value: string): void;
  (e: 'imageUpload', file: File): void;
  (e: 'ready', editor: any): void;
  (e: 'update:modelValue', value: string): void;
}>();

// ---- 编辑器核心 ----
const { editor, isDark, textColor, highlightColor } = useTiptapEditor({
  modelValue: toRef(props, 'modelValue'),
  disabled: toRef(props, 'disabled'),
  placeholder: computed(
    () => props.placeholder || $t('ui.editor.please_input_content'),
  ),
  showToolbar: toRef(props, 'showToolbar'),
  showStatusBar: toRef(props, 'showStatusBar'),
  uploadImage: toRef(props, 'uploadImage'),
  fullHeight: toRef(props, 'fullHeight'),
  height: toRef(props, 'height'),
  config: toRef(props, 'config'),
  emit,
});

// ---- Modal 管理 ----
const {
  linkModalVisible,
  linkUrl,
  openLinkModal,
  handleLinkOk,
  handleLinkCancel,
  codeBlockModalVisible,
  codeBlockLanguage,
  codeBlockContent,
  openCodeBlockModal,
  handleCodeBlockOk,
  handleCodeBlockCancel,
  videoModalVisible,
  videoUrl,
  videoWidth,
  openVideoModal,
  handleVideoOk,
  handleVideoCancel,
  iframeModalVisible,
  iframeUrl,
  iframeWidth,
  iframeHeight,
  iframeTitle,
  iframeAllowFullscreen,
  openIframeModal,
  handleIframeOk,
  handleIframeCancel,
} = useEditorModals(editor);

// ---- 工具栏操作 ----
const fileInputRef = ref<HTMLInputElement>();
const markdownInputRef = ref<HTMLInputElement>();

const toolbarActions = useToolbarActions(
  editor,
  { openLinkModal, openCodeBlockModal, openVideoModal, openIframeModal },
  fileInputRef,
  markdownInputRef,
);

// ---- 辅助 ----
const isActive = (name: string, options?: any) => {
  if (!editor.value) return false;
  return editor.value.isActive(name, options);
};

// 状态栏计算
const statusInfo = computed(() => {
  if (!editor.value) return { chars: 0, words: 0, cursor: '0:0' };

  const text = editor.value.getText();
  const chars = text.length;
  const words = text.trim() ? text.trim().split(/\s+/).length : 0;

  const { from } = editor.value.state.selection;
  const doc = editor.value.state.doc;
  let col = 1;
  let line = 1;
  let pos = 1;
  doc.descendants((node) => {
    if (node.isText) {
      const nodeText = node.text || '';
      for (const element of nodeText) {
        if (pos === from) {
          return false;
        }
        if (element === '\n') {
          line++;
          col = 1;
        } else {
          col++;
        }
        pos++;
      }
    }
    return true;
  });

  return { chars, words, cursor: `${line}:${col}` };
});

// 图片上传处理
const handleImageUpload = async (event: Event) => {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file || !props.uploadImage) {
    emit('imageUpload', file!);
    return;
  }

  try {
    const url = await props.uploadImage(file);
    if (url && editor.value) {
      editor.value.chain().focus().setImage({ src: url }).run();
    }
  } catch (error) {
    console.error('Image upload failed:', error);
  } finally {
    input.value = '';
  }
};

// Markdown 导入处理
const handleMarkdownImport = async (event: Event) => {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) {
    return;
  }

  try {
    const markdown = await file.text();
    const html = marked.parse(markdown);
    if (editor.value) {
      editor.value.commands.setContent(String(html));
    }
  } catch (error) {
    console.error('Markdown import failed:', error);
  } finally {
    input.value = '';
  }
};

// 销毁清理
onUnmounted(() => {
  editor.value?.destroy();
});
</script>

<template>
  <!-- prettier-ignore -->
  <div
    class="tiptap-editor-wrapper"
    :class="{ 'tiptap-editor-dark': isDark }"
    :data-theme="isDark ? 'dark' : 'light'"
    :style="{ height: typeof props.height === 'number' ? `${props.height}px` : props.height }"
  >
    <!-- Toolbar -->
    <TiptapToolbar
      v-if="showToolbar"
      :editor="editor"
      :is-dark="isDark"
      :is-active="isActive"
      :actions="toolbarActions"
      :text-color="textColor"
      :highlight-color="highlightColor"
      :open-link-modal="openLinkModal"
      @image-upload="handleImageUpload"
      @markdown-import="handleMarkdownImport"
    />

    <!-- Editor Content -->
    <div class="tiptap-editor-content-wrapper">
      <EditorContent
        :editor="editor"
        class="tiptap-editor-content"
        :class="{ dark: isDark }"
      />
    </div>

    <!-- Status Bar (绝对定位) -->
    <TiptapStatusBar
      v-if="showStatusBar"
      :is-dark="isDark"
      :status-info="statusInfo"
    />

    <!-- Link Input Dialog -->
    <Modal
      v-model:open="linkModalVisible"
      :title="$t('ui.title.insert_url')"
      :mask-closable="false"
      @cancel="handleLinkCancel"
    >
      <Input
        v-model:value="linkUrl"
        :placeholder="$t('ui.placeholder.input_url')"
        allow-clear
        @keyup.enter="handleLinkOk"
      />
      <template #footer>
        <Button @click="handleLinkCancel">{{ $t('common.cancel') }}</Button>
        <Button type="primary" @click="handleLinkOk">{{ $t('common.confirm') }}</Button>
      </template>
    </Modal>

    <!-- Code Block Insert Dialog -->
    <Modal
      v-model:open="codeBlockModalVisible"
      :title="$t('ui.editor.insertCodeBlock')"
      width="600px"
      :mask-closable="false"
      @cancel="handleCodeBlockCancel"
    >
      <div class="code-block-modal">
        <div class="modal-field">
          <label class="field-label">
            {{ $t('ui.editor.codeLanguage') }}
          </label>
          <Select
            v-model:value="codeBlockLanguage"
            :placeholder="$t('ui.editor.selectLanguage')"
            show-search
            :filter-option="true"
            class="language-select"
          >
            <Select.Option
              v-for="lang in languages"
              :key="lang.value"
              :value="lang.value"
            >
              {{ lang.label }}
            </Select.Option>
          </Select>
        </div>
        <div class="modal-field">
          <label class="field-label">
            {{ $t('ui.editor.codeContent') }}
          </label>
          <textarea
            v-model="codeBlockContent"
            :placeholder="$t('ui.editor.codeContentPlaceholder')"
            class="code-textarea"
            rows="10"
          ></textarea>
        </div>
      </div>
      <template #footer>
        <Button @click="handleCodeBlockCancel">{{ $t('common.cancel') }}</Button>
        <Button type="primary" @click="handleCodeBlockOk">{{ $t('common.confirm') }}</Button>
      </template>
    </Modal>

    <!-- Video Insert Dialog -->
    <Modal
      v-model:open="videoModalVisible"
      :title="$t('ui.editor.insertVideo')"
      width="500px"
      :mask-closable="false"
      @cancel="handleVideoCancel"
    >
      <div class="video-modal">
        <div class="modal-field">
          <label class="field-label">
            {{ $t('ui.editor.videoUrl') }}
          </label>
          <Input
            v-model:value="videoUrl"
            :placeholder="$t('ui.editor.videoUrlPlaceholder')"
            allow-clear
            @keyup.enter="handleVideoOk"
          />
        </div>
        <div class="modal-field">
          <label class="field-label">
            {{ $t('ui.editor.videoWidth') }}
          </label>
          <Select v-model:value="videoWidth" class="width-select">
            <Select.Option value="100%">100%</Select.Option>
            <Select.Option value="75%">75%</Select.Option>
            <Select.Option value="50%">50%</Select.Option>
            <Select.Option value="640px">640px</Select.Option>
            <Select.Option value="800px">800px</Select.Option>
          </Select>
        </div>
      </div>
      <template #footer>
        <Button @click="handleVideoCancel">{{ $t('common.cancel') }}</Button>
        <Button type="primary" @click="handleVideoOk">{{ $t('common.confirm') }}</Button>
      </template>
    </Modal>

    <!-- Iframe Insert Dialog -->
    <Modal
      v-model:open="iframeModalVisible"
      :title="$t('ui.editor.insertIframe')"
      width="500px"
      :mask-closable="false"
      @cancel="handleIframeCancel"
    >
      <div class="iframe-modal">
        <div class="modal-field">
          <label class="field-label">
            {{ $t('ui.editor.iframeUrl') }}
          </label>
          <Input
            v-model:value="iframeUrl"
            :placeholder="$t('ui.editor.iframeUrlPlaceholder')"
            allow-clear
            @keyup.enter="handleIframeOk"
          />
        </div>
        <div class="modal-field">
          <label class="field-label">
            {{ $t('ui.editor.iframeWidth') }}
          </label>
          <Select v-model:value="iframeWidth" class="width-select">
            <Select.Option value="100%">100%</Select.Option>
            <Select.Option value="75%">75%</Select.Option>
            <Select.Option value="50%">50%</Select.Option>
            <Select.Option value="640px">640px</Select.Option>
            <Select.Option value="800px">800px</Select.Option>
          </Select>
        </div>
        <div class="modal-field">
          <label class="field-label">
            {{ $t('ui.editor.iframeHeight') }}
          </label>
          <Select v-model:value="iframeHeight" class="height-select">
            <Select.Option value="500px">500px</Select.Option>
            <Select.Option value="300px">300px</Select.Option>
            <Select.Option value="100%">100%</Select.Option>
          </Select>
        </div>
        <div class="modal-field">
          <label class="field-label">
            {{ $t('ui.editor.iframeTitle') }}
          </label>
          <Input
            v-model:value="iframeTitle"
            :placeholder="$t('ui.editor.iframeTitlePlaceholder')"
            allow-clear
          />
        </div>
        <div class="modal-field">
          <label class="field-label">
            {{ $t('ui.editor.allowFullscreen') }}
          </label>
          <div style="display: flex; gap: 12px; align-items: center">
            <Switch v-model:checked="iframeAllowFullscreen" />
            <span>{{
              iframeAllowFullscreen
                ? $t('ui.editor.allowFullscreenEnabled')
                : $t('ui.editor.allowFullscreenDisabled')
            }}</span>
          </div>
        </div>
      </div>
      <template #footer>
        <Button @click="handleIframeCancel">{{ $t('common.cancel') }}</Button>
        <Button type="primary" @click="handleIframeOk">{{ $t('common.confirm') }}</Button>
      </template>
    </Modal>
  </div>
</template>

<style scoped>
/* ============ CSS 变量（对接 Vben 框架主题系统） ============ */

/*
 * 所有颜色统一通过 hsl(var(--xxx)) 引用框架 CSS 变量，
 * 亮/暗模式由框架自动切换，无需手动维护两套配色。
 */
.tiptap-editor-wrapper {
  /* 背景色系 */
  --tte-bg-primary: hsl(var(--background));
  --tte-bg-secondary: hsl(var(--accent));
  --tte-bg-tertiary: hsl(var(--accent-dark));

  /* 文字色系 */
  --tte-text-primary: hsl(var(--foreground));
  --tte-text-secondary: hsl(var(--muted-foreground));
  --tte-text-muted: hsl(var(--muted-foreground));

  /* 边框色系 */
  --tte-border-primary: hsl(var(--border));
  --tte-border-secondary: hsl(var(--accent-darker));

  /* 代码色系 */
  --tte-code-bg: hsl(var(--muted));
  --tte-code-text: hsl(var(--destructive));

  /* 代码块使用深色背景（亮暗模式统一，与 GitHub 风格一致） */
  --tte-codeblock-bg: hsl(222deg 47% 11%);
  --tte-codeblock-text: hsl(210deg 20% 98%);

  /* 引用色系 */
  --tte-blockquote-border: hsl(var(--border));
  --tte-blockquote-text: hsl(var(--muted-foreground));

  /* 链接色系 */
  --tte-link: hsl(var(--primary));
  --tte-link-hover: hsl(var(--primary));

  /* 工具栏色系 */
  --tte-toolbar-bg: hsl(var(--accent-lighter));
  --tte-toolbar-border: hsl(var(--border));
  --tte-toolbar-btn: hsl(var(--muted-foreground));
  --tte-toolbar-btn-hover-bg: hsl(var(--accent));
  --tte-toolbar-btn-hover-color: hsl(var(--foreground));
  --tte-toolbar-btn-active-bg: hsl(var(--primary) / 15%);
  --tte-toolbar-btn-active: hsl(var(--primary));
  --tte-toolbar-btn-disabled: hsl(var(--muted-foreground) / 50%);

  /* 状态栏色系 */
  --tte-statusbar-bg: hsl(var(--accent-lighter));
  --tte-statusbar-border: hsl(var(--border));

  /* 聚焦色系 */
  --tte-focus-blue: hsl(var(--primary));
  --tte-focus-glow: hsl(var(--primary) / 18%);

  /* 语法高亮色系（集中管理，亮暗模式共用） */
  --tte-hl-comment: hsl(218deg 10% 60%);
  --tte-hl-keyword: hsl(291deg 61% 64%);
  --tte-hl-string: hsl(96deg 38% 64%);
  --tte-hl-title: hsl(207deg 82% 66%);
  --tte-hl-params: hsl(29deg 80% 61%);
  --tte-hl-attr: hsl(4deg 74% 63%);
  --tte-hl-regexp: hsl(186deg 47% 57%);
  --tte-hl-meta: hsl(218deg 14% 71%);
  --tte-hl-built-in: hsl(39deg 67% 66%);

  box-sizing: border-box !important;
  display: flex !important;
  flex-direction: column !important;
  width: 100% !important;
  height: 100% !important;
  padding: 0 !important;
  margin: 0 !important;
  overflow: hidden !important;
  font-family:
    -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;
  background-color: var(--tte-bg-primary);
  border: 1px solid var(--tte-border-primary) !important;
  border-radius: 8px !important;
  transition:
    border-color 0.2s cubic-bezier(0.08, 0.82, 0.17, 1),
    box-shadow 0.2s cubic-bezier(0.08, 0.82, 0.17, 1);
}

/* ============ Editor Content ============ */
.tiptap-editor-content-wrapper {
  display: flex !important;
  flex: 1 !important;
  flex-direction: column !important;
  width: 100% !important;
  height: 100% !important;
  min-height: 0 !important;
  overflow: hidden !important;
  background-color: var(--tte-bg-primary) !important;
}

.tiptap-editor-content {
  display: flex !important;
  flex: 1 !important;
  flex-direction: column !important;
  width: 100% !important;
  height: 100% !important;
  min-height: 0 !important;
  overflow: hidden auto !important;
  scrollbar-color: hsl(var(--border)) hsl(var(--accent));
  scrollbar-width: thin;
  background-color: var(--tte-bg-primary) !important;
}

.tiptap-editor-wrapper :deep(.ProseMirror) {
  box-sizing: border-box;
  flex: 1 !important;
  width: 100% !important;
  height: 100% !important;
  min-height: 260px;
  padding: 16px 16px 40px;
  font-size: 14px;
  line-height: 1.6;
  color: var(--tte-text-primary);
  word-wrap: break-word;
  white-space: pre-wrap;
  cursor: text;
  background-color: transparent;
  outline: none;
  transition:
    background-color 0.2s ease,
    color 0.2s ease !important;
}

/* Placeholder */

.tiptap-editor-wrapper
  :deep(.ProseMirror p.is-editor-empty:first-child::before) {
  float: left;
  height: 0;
  color: var(--tte-text-muted);
  pointer-events: none;
  content: attr(data-placeholder);
}

/* Headings */
.tiptap-editor-wrapper :deep(.ProseMirror h1) {
  margin: 16px 0;
  font-size: 28px;
  font-weight: 700;
  color: var(--tte-text-primary);
}

.tiptap-editor-wrapper :deep(.ProseMirror h2) {
  margin: 12px 0;
  font-size: 24px;
  font-weight: 700;
  color: var(--tte-text-primary);
}

.tiptap-editor-wrapper :deep(.ProseMirror h3) {
  margin: 8px 0;
  font-size: 20px;
  font-weight: 700;
  color: var(--tte-text-primary);
}

/* Paragraphs & Lists */
.tiptap-editor-wrapper :deep(.ProseMirror p) {
  margin: 0 0 8px;
}

.tiptap-editor-wrapper :deep(.ProseMirror ul),
.tiptap-editor-wrapper :deep(.ProseMirror ol) {
  padding-left: 24px;
  margin: 8px 0;
}

.tiptap-editor-wrapper :deep(.ProseMirror li) {
  margin: 4px 0;
}

.tiptap-editor-wrapper :deep(.ProseMirror pre) {
  position: relative;
  padding: 12px;
  padding-top: 36px;
  margin: 8px 0;
  overflow-x: auto;
  color: var(--tte-codeblock-text);
  background-color: var(--tte-codeblock-bg);
  border-radius: 6px;
}

.tiptap-editor-wrapper :deep(.ProseMirror pre code) {
  display: block;
  padding: 0;
  font-family: Monaco, Menlo, 'Courier New', monospace;
  font-size: 13px;
  line-height: 1.6;
  color: inherit;
  background: none;
  border-radius: 0;
}

/* Code Block Language Selector */
.tiptap-editor-wrapper :deep(.ProseMirror pre .code-block-language-selector) {
  position: absolute;
  top: 8px;
  right: 8px;
  z-index: 10;
}

.tiptap-editor-wrapper
  :deep(.ProseMirror pre .code-block-language-selector select) {
  padding: 2px 20px 2px 8px;
  font-family:
    -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;
  font-size: 11px;
  color: hsl(0deg 0% 65%);
  text-transform: uppercase;
  appearance: none;
  cursor: pointer;
  background-color: hsl(0deg 0% 0% / 30%);
  background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' viewBox='0 0 12 12'%3E%3Cpath fill='%239ca3af' d='M6 9L1 4h10z'/%3E%3C/svg%3E");
  background-repeat: no-repeat;
  background-position: right 4px center;
  background-size: 8px;
  border: 1px solid hsl(0deg 0% 100% / 10%);
  border-radius: 3px;
  outline: none;
}

.tiptap-editor-wrapper
  :deep(.ProseMirror pre .code-block-language-selector select:hover) {
  background-color: hsl(0deg 0% 0% / 50%);
  border-color: hsl(0deg 0% 100% / 20%);
}

.tiptap-editor-wrapper
  :deep(.ProseMirror pre .code-block-language-selector select:focus) {
  background-color: hsl(0deg 0% 0% / 60%);
  border-color: var(--tte-focus-blue);
}

/* Syntax Highlighting (lowlight) - 使用 CSS 变量集中管理 */
.tiptap-editor-wrapper :deep(.ProseMirror .hljs-comment),
.tiptap-editor-wrapper :deep(.ProseMirror .hljs-quote) {
  font-style: italic;
  color: var(--tte-hl-comment);
}

.tiptap-editor-wrapper :deep(.ProseMirror .hljs-keyword),
.tiptap-editor-wrapper :deep(.ProseMirror .hljs-selector-tag),
.tiptap-editor-wrapper :deep(.ProseMirror .hljs-literal),
.tiptap-editor-wrapper :deep(.ProseMirror .hljs-type) {
  color: var(--tte-hl-keyword);
}

.tiptap-editor-wrapper :deep(.ProseMirror .hljs-string),
.tiptap-editor-wrapper :deep(.ProseMirror .hljs-number) {
  color: var(--tte-hl-string);
}

.tiptap-editor-wrapper :deep(.ProseMirror .hljs-title),
.tiptap-editor-wrapper :deep(.ProseMirror .hljs-function) {
  color: var(--tte-hl-title);
}

.tiptap-editor-wrapper :deep(.ProseMirror .hljs-params) {
  color: var(--tte-hl-params);
}

.tiptap-editor-wrapper :deep(.ProseMirror [class~='hljs-built_in']),
.tiptap-editor-wrapper :deep(.ProseMirror .hljs-class) {
  color: var(--tte-hl-built-in);
}

.tiptap-editor-wrapper :deep(.ProseMirror .hljs-attr),
.tiptap-editor-wrapper :deep(.ProseMirror .hljs-variable),
.tiptap-editor-wrapper :deep(.ProseMirror .hljs-property) {
  color: var(--tte-hl-attr);
}

.tiptap-editor-wrapper :deep(.ProseMirror .hljs-tag),
.tiptap-editor-wrapper :deep(.ProseMirror .hljs-name) {
  color: var(--tte-hl-attr);
}

.tiptap-editor-wrapper :deep(.ProseMirror .hljs-regexp) {
  color: var(--tte-hl-regexp);
}

.tiptap-editor-wrapper :deep(.ProseMirror .hljs-meta) {
  color: var(--tte-hl-meta);
}

/* Blockquote */
.tiptap-editor-wrapper :deep(.ProseMirror blockquote) {
  padding-left: 12px;
  margin: 8px 0;
  font-style: italic;
  color: var(--tte-blockquote-text);
  border-left: 4px solid var(--tte-blockquote-border);
}

/* Links */
.tiptap-editor-wrapper :deep(.ProseMirror a) {
  color: var(--tte-link);
  text-decoration: underline;
  cursor: pointer;
}

.tiptap-editor-wrapper :deep(.ProseMirror a:hover) {
  color: var(--tte-link-hover);
}

/* Inline Code */
.tiptap-editor-wrapper :deep(.ProseMirror code) {
  padding: 2px 6px;
  font-family: Monaco, Menlo, 'Courier New', monospace;
  font-size: 13px;
  color: var(--tte-code-text);
  background-color: var(--tte-code-bg);
  border-radius: 3px;
}

/* Selection */
.tiptap-editor-wrapper :deep(.ProseMirror ::selection) {
  background-color: hsl(var(--primary) / 30%);
}

/* Images */
.tiptap-editor-wrapper :deep(.ProseMirror img) {
  max-width: 100%;
  height: auto;
  margin: 8px 0;
  border-radius: 4px;
}

/* ============ Scrollbar ============ */
.tiptap-editor-content::-webkit-scrollbar {
  width: 8px;
  height: 8px;
}

.tiptap-editor-content::-webkit-scrollbar-track {
  background: hsl(var(--accent));
}

.tiptap-editor-content::-webkit-scrollbar-thumb {
  background: hsl(var(--border));
  border-radius: 4px;
}

.tiptap-editor-content::-webkit-scrollbar-thumb:hover {
  background: hsl(var(--muted-foreground));
}

/* ============ Focus State ============ */
.tiptap-editor-wrapper:focus-within {
  border-color: var(--tte-focus-blue) !important;
  box-shadow: 0 0 0 3px var(--tte-focus-glow) !important;
}

/* ============ Transitions ============ */
.tiptap-editor-wrapper,
.tiptap-editor-wrapper :deep(*) {
  transition:
    background-color 0.2s ease,
    color 0.2s ease,
    border-color 0.2s ease !important;
}

/* ============ Utility ============ */
.hidden {
  display: none;
}

/* ============ Video Styles ============ */
.tiptap-editor-wrapper :deep(.ProseMirror video) {
  display: block;
  max-width: 100%;
  height: auto;
  margin: 12px 0;
  cursor: pointer;
  border-radius: 6px;
}

.tiptap-editor-wrapper :deep(.ProseMirror video:hover) {
  box-shadow: 0 4px 12px hsl(0deg 0% 0% / 15%);
}

.tiptap-editor-wrapper :deep(.ProseMirror .ProseMirror-selectednode video) {
  outline: 3px solid var(--tte-link);
  outline-offset: 2px;
}

/* ============ Modal Styles ============ */
.code-block-modal {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.modal-field {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.field-label {
  font-size: 14px;
  font-weight: 500;
  color: var(--tte-text-primary);
}

.language-select {
  width: 100%;
}

.code-textarea {
  width: 100%;
  padding: 8px 12px;
  font-family: Monaco, Menlo, 'Courier New', monospace;
  font-size: 13px;
  line-height: 1.5;
  color: var(--tte-text-primary);
  resize: vertical;
  background-color: var(--tte-bg-primary);
  border: 1px solid var(--tte-border-primary);
  border-radius: 4px;
  transition: border-color 0.2s ease;
}

.code-textarea:focus {
  border-color: var(--tte-focus-blue);
  outline: none;
  box-shadow: 0 0 0 3px var(--tte-focus-glow);
}

.video-modal,
.iframe-modal {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.width-select,
.height-select {
  width: 100%;
}

/* ============ Dialog Footer ============ */
.dialog-footer {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
}
</style>
