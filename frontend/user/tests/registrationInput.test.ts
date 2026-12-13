import test from 'node:test'
import assert from 'node:assert/strict'
import {
  AUTH_TUTORIAL_PATH,
  checkRegistrationPassword,
  composeRegistrationEmail,
  splitAllowedEmailLocalInput,
  stripTrailingBareAt,
} from '../src/utils/registrationInput.ts'

const allowedDomains = ['gmail.com', 'qq.com', '163.com', 'foxmail.com']

test('splitAllowedEmailLocalInput extracts prefix and canonical domain when pasted full email matches allowlist', () => {
  assert.deepEqual(splitAllowedEmailLocalInput('alice@qq.com', allowedDomains), {
    localPart: 'alice',
    matchedDomain: 'qq.com',
  })
  assert.deepEqual(splitAllowedEmailLocalInput('  Bob.User@GMAIL.COM  ', allowedDomains), {
    localPart: 'Bob.User',
    matchedDomain: 'gmail.com',
  })
})

test('splitAllowedEmailLocalInput preserves raw text when domain is incomplete or disallowed', () => {
  assert.deepEqual(splitAllowedEmailLocalInput('alice', allowedDomains), {
    localPart: 'alice',
    matchedDomain: null,
  })
  assert.deepEqual(splitAllowedEmailLocalInput('alice@', allowedDomains), {
    localPart: 'alice@',
    matchedDomain: null,
  })
  assert.deepEqual(splitAllowedEmailLocalInput('alice@outlook.com', allowedDomains), {
    localPart: 'alice@outlook.com',
    matchedDomain: null,
  })
  assert.deepEqual(splitAllowedEmailLocalInput('a@b@qq.com', allowedDomains), {
    localPart: 'a@b@qq.com',
    matchedDomain: null,
  })
})

test('composeRegistrationEmail avoids double-@ and preserves disallowed domain for allowlist error message', () => {
  assert.equal(
    composeRegistrationEmail(true, '', 'alice', 'gmail.com', allowedDomains),
    'alice@gmail.com',
  )
  assert.equal(
    composeRegistrationEmail(true, '', 'alice@QQ.com', 'gmail.com', allowedDomains),
    'alice@qq.com',
  )
  assert.equal(
    composeRegistrationEmail(true, '', 'alice@', 'gmail.com', allowedDomains),
    'alice@gmail.com',
  )
  assert.equal(
    composeRegistrationEmail(true, '', 'alice@outlook.com', 'gmail.com', allowedDomains),
    'alice@outlook.com',
  )
  assert.equal(
    composeRegistrationEmail(false, '  alice@example.com  ', '', '', allowedDomains),
    'alice@example.com',
  )
  assert.equal(stripTrailingBareAt('  alice@  '), 'alice')
})

test('checkRegistrationPassword enforces 8+ chars with uppercase, lowercase and number', () => {
  assert.equal(checkRegistrationPassword(''), null)
  assert.equal(checkRegistrationPassword('Abc1234'), 'too_short')
  assert.equal(checkRegistrationPassword('12345678'), 'missing_complexity')
  assert.equal(checkRegistrationPassword('abcd1234'), 'missing_complexity')
  assert.equal(checkRegistrationPassword('ABCD1234'), 'missing_complexity')
  assert.equal(checkRegistrationPassword('Abcdefgh'), 'missing_complexity')
  assert.equal(checkRegistrationPassword('Abcd1234'), null)
  assert.equal(checkRegistrationPassword('Abcd1234!@#'), null)
  assert.equal(AUTH_TUTORIAL_PATH, '/blog/delivery')
})

test('forgot-password i18n keys are populated across zh-CN, zh-TW, and en-US', async () => {
  const fs = await import('node:fs/promises')
  const path = await import('node:path')
  const { deepMergeLocaleRecord } = await import('../src/extensions/maimen/merge.ts')
  const localesDir = path.resolve(import.meta.dirname, '../src/i18n/locales')
  const extLocalesDir = path.resolve(import.meta.dirname, '../src/extensions/maimen/locales')
  for (const file of ['zh-CN.json', 'zh-TW.json', 'en-US.json']) {
    const baseRaw = await fs.readFile(path.join(localesDir, file), 'utf8')
    const extRaw = await fs.readFile(path.join(extLocalesDir, file), 'utf8')
    const data = deepMergeLocaleRecord(JSON.parse(baseRaw), JSON.parse(extRaw)) as Record<string, any>
    assert.ok(String(data?.auth?.login?.forgot || '').trim().length > 0, `missing auth.login.forgot in ${file}`)
    assert.ok(String(data?.auth?.forgot?.codeSentNotice || '').trim().length > 0, `missing auth.forgot.codeSentNotice in ${file}`)
    assert.ok(String(data?.auth?.register?.passwordHint || '').trim().length > 0, `missing auth.register.passwordHint in ${file}`)
    assert.ok(String(data?.auth?.register?.codeSpamHint || '').trim().length > 0, `missing auth.register.codeSpamHint in ${file}`)
  }
})
