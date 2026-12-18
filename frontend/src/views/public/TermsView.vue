<script setup>
import { useI18n } from 'vue-i18n'
import { getProgram } from '../../program.js'

const { t, tm, rt } = useI18n()

// A program with its own terms_text shows that text (paragraphs split on blank
// lines); otherwise the built-in Solytics terms from the locale files.
const program = getProgram()
const own = program?.terms_text?.trim()
  ? program.terms_text.trim().split(/\n\s*\n/).map((p) => p.trim())
  : null
</script>

<template>
  <main class="mx-auto grid max-w-2xl gap-8 px-5 py-12 text-text md:py-20">
    <header class="grid gap-2">
      <h1 class="text-3xl leading-tight font-semibold tracking-tight text-balance">{{ t('terms.title') }}</h1>
      <p v-if="own" class="text-sm text-muted">{{ t('terms.versionOf', { version: program.terms_version }) }}</p>
      <template v-else>
        <p class="text-sm text-muted">{{ t('terms.version') }}</p>
        <p class="text-sm text-muted">{{ t('terms.note') }}</p>
      </template>
    </header>
    <section v-if="own" class="grid gap-3">
      <p v-for="(paragraph, i) in own" :key="i" class="whitespace-pre-line">{{ paragraph }}</p>
    </section>
    <template v-else>
      <section v-for="(section, i) in tm('terms.sections')" :key="i" class="grid gap-3">
        <h2 class="text-xl font-semibold tracking-tight">{{ rt(section.heading) }}</h2>
        <p v-for="(paragraph, j) in section.paragraphs" :key="j">{{ rt(paragraph) }}</p>
      </section>
    </template>
  </main>
</template>
