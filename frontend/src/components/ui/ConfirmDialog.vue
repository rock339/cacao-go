<template>
  <a-modal
    :open="open"
    :title="title"
    :width="420"
    :ok-text="confirmText || $t('common.confirm')"
    :cancel-text="cancelText || $t('common.cancel')"
    :confirm-loading="loading"
    :ok-button-props="{ danger }"
    :mask-closable="!loading"
    :closable="!loading"
    :keyboard="!loading"
    destroy-on-close
    @ok="$emit('confirm')"
    @cancel="$emit('cancel')"
  >
    <p class="confirm-lead">{{ message }}</p>
    <ul v-if="details.length" class="confirm-details">
      <li v-for="item in details" :key="item">{{ item }}</li>
    </ul>
    <p v-if="note" class="confirm-note">{{ note }}</p>
  </a-modal>
</template>

<script setup>
defineProps({
  open: { type: Boolean, default: false },
  title: { type: String, default: '' },
  message: { type: String, default: '' },
  details: { type: Array, default: () => [] },
  note: { type: String, default: '' },
  confirmText: { type: String, default: '' },
  cancelText: { type: String, default: '' },
  loading: { type: Boolean, default: false },
  danger: { type: Boolean, default: true }
})

defineEmits(['confirm', 'cancel'])
</script>
