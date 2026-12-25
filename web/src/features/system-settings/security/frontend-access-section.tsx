/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'

import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormLabel,
} from '@/components/ui/form'
import { Switch } from '@/components/ui/switch'

import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

const frontendAccessSchema = z.object({
  ChinaIPAccessBlockEnabled: z.boolean(),
})

type FrontendAccessFormValues = z.infer<typeof frontendAccessSchema>

type FrontendAccessSectionProps = {
  defaultValues: FrontendAccessFormValues
}

export function FrontendAccessSection({
  defaultValues,
}: FrontendAccessSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const form = useForm<FrontendAccessFormValues>({
    resolver: zodResolver(frontendAccessSchema),
    mode: 'onChange',
    defaultValues,
  })

  useEffect(() => {
    form.reset(defaultValues)
  }, [defaultValues, form])

  const onSubmit = async (values: FrontendAccessFormValues) => {
    if (
      values.ChinaIPAccessBlockEnabled !==
      defaultValues.ChinaIPAccessBlockEnabled
    ) {
      await updateOption.mutateAsync({
        key: 'ChinaIPAccessBlockEnabled',
        value: values.ChinaIPAccessBlockEnabled,
      })
    }
  }

  return (
    <SettingsSection title={t('Frontend Access Control')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
            saveLabel='Save frontend access settings'
          />
          <FormField
            control={form.control}
            name='ChinaIPAccessBlockEnabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>
                    {t(
                      'Block mainland China IPs from accessing frontend pages'
                    )}
                  </FormLabel>
                  <FormDescription>
                    {t(
                      'Only frontend pages are blocked; API and Relay requests are unaffected.'
                    )}
                  </FormDescription>
                </SettingsSwitchContent>
                <FormControl>
                  <Switch
                    checked={field.value}
                    onCheckedChange={field.onChange}
                  />
                </FormControl>
              </SettingsSwitchItem>
            )}
          />
          <p className='text-muted-foreground text-sm'>
            {t(
              'When enabled, visitors from mainland China receive a 403 page when opening the web UI. API and Relay endpoints remain available.'
            )}
          </p>
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
