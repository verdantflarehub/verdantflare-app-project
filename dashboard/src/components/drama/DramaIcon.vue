<script setup lang="ts">
defineProps<{kind:string}>()
const paths:Record<string,string>={
  script:'M6 3h9l4 4v14H5V3h1 M14 3v5h5 M9 12h6 M9 16h4',
  character:'M16 8a4 4 0 1 1-8 0 4 4 0 0 1 8 0 M4 21v-1a8 6 0 0 1 16 0v1',
  location:'M19 10c0 5-7 11-7 11S5 15 5 10a7 7 0 0 1 14 0 M14.5 10a2.5 2.5 0 1 1-5 0 2.5 2.5 0 0 1 5 0',
  wardrobe:'M9.5 6a2.5 2.5 0 1 1 3.4 2.3q-.9.4-.9 1.7v1L3 17a1 1 0 0 0 .6 2h16.8a1 1 0 0 0 .6-2l-9-6',
  prop:'m12 2 9 5v10l-9 5-9-5V7z M3 7l9 5 9-5 M12 12v10 M7.5 4.5l9 5',
  continuity:'M3 7h15l-3-3m3 3-3 3 M21 17H6l3 3m-3-3 3-3',
  sound:'M4 15v-4a8 8 0 0 1 16 0v4 M4 13h3v7H5a2 2 0 0 1-2-2v-3q0-2 1-2 M20 13h-3v7h2a2 2 0 0 0 2-2v-3q0-2-1-2',
  music:'M9 18V6l11-3v12 M9 10l11-3 M9 18a3 2.5 0 1 1-6 0 3 2.5 0 0 1 6 0 M20 15a3 2.5 0 1 1-6 0 3 2.5 0 0 1 6 0',
  overview:'M3 4h7v6H3z M14 4h7v10h-7z M3 14h7v6H3z M14 18h7v2h-7z',
  boards:'M3 4h18v16H3z M3 9h18 M3 15h18 M9 9v6 M15 9v6',
  quality:'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0 M8 12l3 3 5-6',
  editing:'M8 6a3 3 0 1 1-6 0 3 3 0 0 1 6 0 M8 18a3 3 0 1 1-6 0 3 3 0 0 1 6 0 M7 8l14 12 M7 16 21 4',
  delivery:'M3 15v5h18v-5 M12 16V3 M7 8l5-5 5 5',
  film:'M3 8h18v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z M3 8l-.5-3 17-3 .5 3z M7 4.3l2 2.5 M13 3.2l2 2.5 M10 12l5 2.5-5 2.5z'
}
</script>
<template>
  <svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor"
       stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path :d="paths[kind]"/>
  </svg>
</template>
