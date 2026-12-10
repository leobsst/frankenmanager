<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import type { DropdownMenuItem, TableColumn } from '@nuxt/ui'
import { useI18n } from 'vue-i18n'
import PageHeader from '../../components/shared/PageHeader.vue'
import MiniStats from '../../components/shared/MiniStats.vue'
import PageTabs from '../../components/shared/PageTabs.vue'
import TwoColumns from '../../components/shared/TwoColumns.vue'
import ResourceTable from '../../components/shared/ResourceTable.vue'
import NameCell from '../../components/shared/NameCell.vue'
import SideForm from '../../components/shared/SideForm.vue'
import InfoBanner from '../../components/shared/InfoBanner.vue'
import IntegrationExamples, { type IntegrationExample } from '../../components/shared/IntegrationExamples.vue'
import MailMessages from '../../components/mail/MailMessages.vue'
import MailCompose from '../../components/mail/MailCompose.vue'
import { MAIL_DOMAIN, actions, serviceEnabled, state, toast, type MailDetail, type MailDraft, type MailFolder, type Mailbox } from '../../composables/useFm'
import { formatBytes, formatDateTime, formatNumber } from '../../i18n'

const { t } = useI18n()

// Local SMTP server of the daemon: `frankenmanager service enable mail`, messages and addresses through /api/v1/mail.
const mail = computed(() => state.mail)
const info = computed(() => state.mail.info)
const c = state.config
const port = computed(() => info.value?.port ?? (Number(c.MAIL_SMTP_PORT) || 1025))
const imapPort = computed(() => info.value?.imap_port ?? (Number(c.MAIL_IMAP_PORT) || 1143))
const mailboxes = computed<Mailbox[]>(() => info.value?.mailboxes ?? [])

const tab = ref('messages')
const tabs = computed(() => [
  { label: t('mail.tabs.messages'), value: 'messages' },
  { label: t('mail.tabs.addresses'), value: 'addresses' },
  { label: t('mail.tabs.integration'), value: 'integration' },
])

const enabled = computed(() => serviceEnabled('mail'))
const up = computed(() => mail.value.running && !mail.value.error)
const stats = computed(() => {
  const counts = info.value?.counts
  return [
    {
      label: t('common.status'),
      value: up.value ? t('mail.stats.online') : enabled.value ? t('mail.stats.stopped') : t('mail.stats.disabled'),
      sub: mail.value.error || (up.value ? t('mail.stats.onlineSub') : enabled.value ? t('mail.stats.stoppedSub') : 'service enable mail'),
    },
    {
      label: t('mail.stats.messages'), value: formatNumber(counts?.total ?? 0),
      sub: t('mail.stats.messagesSub', { unread: formatNumber(counts?.unread ?? 0), size: formatBytes(counts?.bytes ?? 0) }),
    },
    {
      label: t('mail.tabs.addresses'), value: formatNumber(mailboxes.value.length),
      sub: t('mail.stats.addressesSub', { n: formatNumber(counts?.unassigned ?? 0) }, counts?.unassigned ?? 0),
    },
  ]
})

// ---------- Messages ----------
/** Folder shown in the Messages tab: also chosen from the menu of an address. */
const view = reactive<{ folder: MailFolder; mailbox?: number }>({ folder: 'all' })
function show(folder: MailFolder, m?: Mailbox) {
  Object.assign(view, { folder, mailbox: m?.id })
  tab.value = 'messages'
}

// ---------- Compose ----------
const composing = ref(false)
const blankDraft = (): MailDraft => ({ from: mailboxes.value[0]?.address ?? '', to: [], cc: [], bcc: [], subject: '', text: '', html: '', files: [] })
const draft = ref<MailDraft>(blankDraft())
function compose(d?: Partial<MailDraft>) {
  draft.value = { ...blankDraft(), ...d }
  composing.value = true
}
/** Reply to the sender, from the address it was sent to when it is a local one. */
function reply(m: MailDetail) {
  const local = mailboxes.value.flatMap((b) => [b.address, ...b.aliases])
  const from = m.recipients.find((r) => local.includes(r)) ?? m.recipients[0] ?? ''
  const to = (m.reply_to.length ? m.reply_to : m.from_list).map((a) => a.address)
  const quoted = (m.text || '').split('\n').map((l) => `> ${l}`).join('\n')
  compose({
    from, to, subject: /^re:/i.test(m.subject) ? m.subject : `Re: ${m.subject}`, inReplyTo: m.message_id,
    text: `\n\n${t('mail.compose.quote', { date: formatDateTime(m.date ?? m.received_at), from: m.from.address })}\n${quoted}`,
  })
}

// ---------- Addresses ----------
const columns = computed<TableColumn<Mailbox>[]>(() => [
  { accessorKey: 'address', header: t('mail.columns.address') },
  { id: 'aliases', header: t('mail.columns.aliases'), meta: { class: { th: 'max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'inbox', header: t('mail.columns.inbox'), meta: { class: { th: 'w-24' } } },
  { id: 'sent', header: t('mail.columns.sent'), meta: { class: { th: 'w-20 max-md:hidden', td: 'max-md:hidden' } } },
  { id: 'actions', header: '', meta: { class: { th: 'w-10', td: 'pr-0' } } },
])

const form = reactive({ id: 0, address: '', name: '', aliases: '' })
const formError = ref<string>()
const editing = computed(() => mailboxes.value.find((m) => m.id === form.id))
function edit(m: Mailbox) {
  Object.assign(form, { id: m.id, address: m.address, name: m.name, aliases: m.aliases.join(', ') })
  formError.value = undefined
}
function resetForm() {
  Object.assign(form, { id: 0, address: '', name: '', aliases: '' })
  formError.value = undefined
}
async function submitMailbox() {
  formError.value = (await actions.saveMailbox({
    id: form.id || undefined, address: form.address, name: form.name, aliases: form.aliases.split(/[\s,;]+/),
  })) ?? undefined
  if (!formError.value) resetForm()
}
function mailboxMenu(m: Mailbox): DropdownMenuItem[][] {
  return [
    [
      { label: t('mail.menu.inbox'), icon: 'i-lucide-inbox', onSelect: () => show('inbox', m) },
      { label: t('mail.menu.sent'), icon: 'i-lucide-send', onSelect: () => show('sent', m) },
      { label: t('mail.menu.write'), icon: 'i-lucide-pen-line', onSelect: () => compose({ from: m.address }) },
      { label: t('common.copy'), icon: 'i-lucide-copy', onSelect: () => { navigator.clipboard?.writeText(m.address); toast('info', t('mail.copied'), m.address) } },
      { label: t('common.edit'), icon: 'i-lucide-pencil', onSelect: () => edit(m) },
    ],
    [{ label: t('common.delete'), icon: 'i-lucide-trash-2', color: 'error', onSelect: () => { void actions.deleteMailbox(m); if (form.id === m.id) resetForm() } }],
  ]
}

// ---------- Integration ----------
/**
 * The apps of the PHP containers reach smtp.frankenmanager.test like this machine (host network, its hosts file):
 * no authentication or encryption needed, any user and password accepted, STARTTLS offered with the mkcert certificate.
 */
const sender = computed(() => mailboxes.value[0]?.address ?? 'hello@example.test')
const INTEGRATIONS = computed<IntegrationExample[]>(() => {
  const host = MAIL_DOMAIN
  const p = port.value
  const from = sender.value
  const frameworks = t('mail.integration.groups.frameworks')
  const other = t('mail.integration.groups.other')
  const security = info.value?.tls ? t('mail.integration.client.securityTls') : t('mail.integration.client.securityNone')
  // A mail client reads the messages of an address through the IMAP server, when it is on.
  const client: IntegrationExample[] = info.value?.imap ? [{
    id: 'client', label: t('mail.integration.client.label'), group: other, file: t('mail.integration.client.file'),
    code: () => [
      `# ${t('mail.integration.client.incoming')}`,
      `${t('mail.integration.client.server')}: ${host}`, `${t('mail.integration.client.port')}: ${imapPort.value}`,
      `${t('mail.integration.client.security')}: ${security}`, `${t('mail.integration.client.user')}: ${from}`,
      `${t('mail.integration.client.password')}: ${t('mail.integration.client.passwordValue')}`,
      '',
      `# ${t('mail.integration.client.outgoing')}`,
      `${t('mail.integration.client.server')}: ${host}`, `${t('mail.integration.client.port')}: ${p}`,
      `${t('mail.integration.client.security')}: ${security}`, `${t('mail.integration.client.auth')}: ${t('mail.integration.client.authValue')}`,
    ].join('\n'),
  }] : []
  return [
    {
      id: 'laravel', label: 'Laravel', group: frameworks, file: '.env',
      code: () => ['MAIL_MAILER=smtp', `MAIL_HOST=${host}`, `MAIL_PORT=${p}`, 'MAIL_USERNAME=null', 'MAIL_PASSWORD=null',
        'MAIL_SCHEME=null', `MAIL_FROM_ADDRESS="${from}"`, 'MAIL_FROM_NAME="${APP_NAME}"'].join('\n'),
    },
    {
      id: 'symfony', label: 'Symfony', group: frameworks, file: '.env',
      code: () => [`# ${t('mail.integration.symfonyComment')}`, `MAILER_DSN=smtp://${host}:${p}`].join('\n'),
    },
    {
      id: 'wordpress', label: 'WordPress', group: frameworks, file: 'wp-content/mu-plugins/local-mail.php',
      code: () => [
        '<?php',
        "add_action('phpmailer_init', function ($mailer) {",
        '    $mailer->isSMTP();',
        `    $mailer->Host = '${host}';`,
        `    $mailer->Port = ${p};`,
        '    $mailer->SMTPAuth = false;',
        '    $mailer->SMTPAutoTLS = false;',
        '});',
      ].join('\n'),
    },
    {
      id: 'phpmailer', label: 'PHPMailer', group: 'PHP', file: 'mail.php',
      code: () => [
        '<?php',
        '// composer require phpmailer/phpmailer',
        "require __DIR__ . '/vendor/autoload.php';",
        '',
        'use PHPMailer\\PHPMailer\\PHPMailer;',
        '',
        '$mail = new PHPMailer(true);',
        '$mail->isSMTP();',
        `$mail->Host = '${host}';`,
        `$mail->Port = ${p};`,
        '$mail->SMTPAuth = false;',
        '$mail->SMTPAutoTLS = false;',
        `$mail->setFrom('${from}');`,
        "$mail->addAddress('someone@example.test');",
        "$mail->Subject = 'Hello';",
        "$mail->Body = 'Hello from FrankenManager';",
        '$mail->send();',
      ].join('\n'),
    },
    {
      id: 'node', label: 'Node.js', group: other, file: 'mail.mjs',
      code: () => [
        '// npm install nodemailer',
        "import nodemailer from 'nodemailer'",
        '',
        `const transport = nodemailer.createTransport({ host: '${host}', port: ${p}, secure: false, ignoreTLS: true })`,
        `await transport.sendMail({ from: '${from}', to: 'someone@example.test', subject: 'Hello', text: 'Hello' })`,
      ].join('\n'),
    },
    {
      id: 'python', label: 'Python', group: other, file: 'mail.py',
      code: () => [
        'import smtplib',
        'from email.message import EmailMessage',
        '',
        'msg = EmailMessage()',
        `msg['From'] = '${from}'`,
        "msg['To'] = 'someone@example.test'",
        "msg['Subject'] = 'Hello'",
        "msg.set_content('Hello')",
        '',
        `with smtplib.SMTP('${host}', ${p}) as smtp:`,
        '    smtp.send_message(msg)',
      ].join('\n'),
    },
    {
      id: 'curl', label: 'curl', group: other, file: t('mail.integration.terminal'),
      code: () => [
        `printf 'Subject: Hello\\r\\nFrom: ${from}\\r\\nTo: someone@example.test\\r\\n\\r\\nHello\\r\\n' |`,
        `  curl smtp://${host}:${p} --mail-from ${from} --mail-rcpt someone@example.test --upload-file -`,
      ].join('\n'),
    },
    ...client,
  ]
})
const settings = computed(() => [
  { label: t('mail.settings.host'), value: `${MAIL_DOMAIN}:${port.value}` },
  { label: t('mail.settings.local'), value: `127.0.0.1:${port.value}` },
  { label: t('mail.settings.imap'), value: info.value?.imap ? `${MAIL_DOMAIN}:${imapPort.value}` : t('mail.settings.imapOff') },
  { label: t('mail.settings.auth'), value: t('mail.settings.authValue') },
  { label: t('mail.settings.tls'), value: info.value?.tls ? t('mail.settings.tlsOn') : t('mail.settings.tlsOff') },
  { label: t('mail.settings.maxSize'), value: t('mail.settings.mb', { n: info.value?.max_size_mb ?? (Number(c.MAIL_MAX_SIZE) || 25) }) },
  { label: t('mail.settings.listen'), value: info.value?.listen_ip ?? (c.MAIL_LISTEN_IP || '127.0.0.1') },
  { label: t('mail.settings.dir'), value: info.value?.dir ?? c.MAIL_DIR ?? '' },
])
</script>

<template>
  <!-- Turned on and off in Configuration only: the page is hidden while the mail server is off (nav.ts). -->
  <PageHeader :title="t('nav.mail')" :subtitle="t('mail.subtitle')">
    <UButton icon="i-lucide-pen-line" :label="t('mail.compose.open')" size="lg" :disabled="!up" @click="compose()" />
  </PageHeader>
  <MiniStats :items="stats" :cols="3" />
  <PageTabs v-model="tab" :items="tabs" />

  <!-- Messages: list and reader -->
  <MailMessages
    v-if="tab === 'messages'" v-model:folder="view.folder" v-model:mailbox="view.mailbox" :mailboxes="mailboxes"
    :can-send="up" @reply="reply"
  />

  <!-- Addresses -->
  <TwoColumns v-else-if="tab === 'addresses'">
    <ResourceTable
      :title="t('mail.tabs.addresses')" :loading="!state.pageData.mail" storage-key="mail-addresses" :data="mailboxes" :columns="columns"
      search-key="address" :empty="t('mail.empty.addresses')" :row-action="(m: Mailbox) => show('inbox', m)"
    >
      <template #address-cell="{ row }">
        <NameCell icon="i-lucide-at-sign" :name="row.original.address" :sub="row.original.name || undefined" />
      </template>
      <template #aliases-cell="{ row }">
        <span class="flex flex-wrap gap-1">
          <UBadge v-for="a in row.original.aliases" :key="a" :label="a" color="neutral" variant="soft" />
          <span v-if="!row.original.aliases.length" class="text-dimmed">—</span>
        </span>
      </template>
      <template #inbox-cell="{ row }">
        {{ formatNumber(row.original.inbox) }}
        <UBadge v-if="row.original.unread" :label="formatNumber(row.original.unread)" color="primary" variant="soft" class="ml-1" />
      </template>
      <template #sent-cell="{ row }">{{ formatNumber(row.original.sent) }}</template>
      <template #actions-cell="{ row }">
        <UDropdownMenu :items="mailboxMenu(row.original)" :content="{ align: 'end' }">
          <UButton color="neutral" variant="ghost" icon="i-lucide-ellipsis" :aria-label="t('common.actions')" />
        </UDropdownMenu>
      </template>
    </ResourceTable>

    <SideForm
      :title="editing ? t('mail.form.editTitle', { address: editing.address }) : t('mail.form.title')"
      :description="t('mail.form.description')" :hint="t('mail.form.hint')" @submit="submitMailbox"
    >
      <UFormField :label="t('mail.form.address')" :error="formError" required>
        <UInput v-model="form.address" type="email" placeholder="alice@app.test" size="lg" class="w-full" autocomplete="off" @update:model-value="formError = undefined" />
      </UFormField>
      <UFormField :label="t('common.name')" :help="t('mail.form.nameHelp')">
        <UInput v-model="form.name" placeholder="Alice" size="lg" class="w-full" />
      </UFormField>
      <UFormField :label="t('mail.columns.aliases')" :help="t('mail.form.aliasesHelp')">
        <UTextarea v-model="form.aliases" :rows="3" placeholder="contact@app.test, *@shop.test" class="w-full" autoresize />
      </UFormField>
      <div class="flex gap-2">
        <UButton v-if="form.id" color="neutral" variant="outline" :label="t('common.cancel')" size="lg" class="flex-1 justify-center" @click="resetForm" />
        <UButton type="submit" :label="form.id ? t('common.save') : t('mail.form.submit')" size="lg" class="flex-1 justify-center" :disabled="!form.address.trim()" />
      </div>
    </SideForm>
  </TwoColumns>

  <!-- Integration -->
  <TwoColumns v-else>
    <IntegrationExamples
      :title="t('mail.integration.title')" :subtitle="t('mail.integration.subtitle')" storage-key="fm-mail-integration" :examples="INTEGRATIONS"
      :mask="(v: string) => v" :use-label="t('mail.integration.use')" :copied-title="t('mail.integration.copied')"
      :copied-help="(file: string) => t('mail.integration.copiedHelp', { file })"
    >
      <template #notes>
        <p class="mt-3 text-[11px] leading-4 text-muted">{{ t('mail.integration.note', { host: MAIL_DOMAIN, port }) }}</p>
      </template>
    </IntegrationExamples>

    <UCard>
      <h2 class="text-base font-semibold text-highlighted">{{ t('mail.settings.title') }}</h2>
      <p class="mt-1.5 fm-hint">{{ t('mail.settings.subtitle') }}</p>
      <dl class="mt-5 flex flex-col gap-3 text-xs">
        <div v-for="s in settings" :key="s.label">
          <dt class="text-muted">{{ s.label }}</dt>
          <dd class="mt-0.5 truncate font-mono text-highlighted" :title="s.value">{{ s.value }}</dd>
        </div>
      </dl>
      <UButton color="neutral" variant="outline" :label="t('mail.settings.edit')" to="/configuration" block class="mt-5" />
    </UCard>
  </TwoColumns>

  <InfoBanner>{{ t('mail.banner', { host: MAIL_DOMAIN }) }}</InfoBanner>

  <MailCompose v-model:open="composing" :draft="draft" :mailboxes="mailboxes" :max-size-mb="info?.max_size_mb ?? 25" />
</template>
