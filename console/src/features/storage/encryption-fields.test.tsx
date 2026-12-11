import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type { DriverMeta } from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { DriverFieldsForm } from './driver-fields-form'

function StatefulHarness({
  driver,
  initial,
}: {
  driver: DriverMeta
  initial: Record<string, unknown>
}) {
  const [values, setValues] = useState(initial)
  return (
    <div>
      <DriverFieldsForm driver={driver} values={values} onChange={setValues} idPrefix='enc-test' />
      <pre data-testid='driver-values-json'>{JSON.stringify(values)}</pre>
    </div>
  )
}

describe('Storage DriverFieldsForm encryption fields', () => {
  it('exposes S3 SSE mode and conditionally enables KMS key input for sse-kms', async () => {
    await i18n.changeLanguage('en')

    const s3Driver: DriverMeta = {
      driver: 's3',
      kind: 'blob',
      displayName: 'S3',
      fields: [
        { key: 'bucket', type: 'string', required: true },
        { key: 'sseMode', type: 'enum', default: 'none', options: ['none', 'sse-s3', 'sse-kms'] },
        { key: 'sseKmsKeyId', type: 'string' },
      ],
    }

    const s3Screen = await render(
      <StatefulHarness driver={s3Driver} initial={{ bucket: 'blobs', sseMode: 'none' }} />,
    )

    await expect.element(s3Screen.getByTestId('driver-field-sseKmsKeyId')).toBeDisabled()
    await userEvent.selectOptions(s3Screen.getByTestId('driver-field-sseMode'), 'sse-kms')
    await expect.element(s3Screen.getByTestId('driver-field-sseKmsKeyId')).toBeEnabled()
    await userEvent.fill(
      s3Screen.getByTestId('driver-field-sseKmsKeyId'),
      'arn:aws:kms:us-east-1:123:key/abc',
    )
    await expect
      .element(s3Screen.getByTestId('driver-values-json'))
      .toHaveTextContent('arn:aws:kms:us-east-1:123:key/abc')
  })

  it('exposes Local driver encryptAtRest toggle', async () => {
    await i18n.changeLanguage('en')

    const localDriver: DriverMeta = {
      driver: 'local',
      kind: 'blob',
      displayName: 'Local FS',
      fields: [
        { key: 'root', type: 'string', required: true },
        { key: 'encryptAtRest', type: 'bool', default: false },
      ],
    }

    const localScreen = await render(
      <StatefulHarness driver={localDriver} initial={{ root: '.data/blobs', encryptAtRest: false }} />,
    )
    await userEvent.click(localScreen.getByTestId('driver-field-encryptAtRest'))
    await expect
      .element(localScreen.getByTestId('driver-values-json'))
      .toHaveTextContent('"encryptAtRest":true')
  })
})
