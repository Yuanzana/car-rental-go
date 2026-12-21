<template>
  <span v-if="status" class="tool-pill">{{ status }}</span>
</template>

<script setup lang="ts">
defineProps<{ status?: string }>()
</script>

<style scoped>
.tool-pill {
  padding: 5px 10px;
  border-radius: 100px;
  background: var(--brand-soft);
  color: var(--brand-deep);
  font-size: 11px;
}
</style>
