import { FieldGroup } from "@/pages/admin-settings/FieldGroup";
import { SettingField } from "@/pages/admin-settings/SettingField";

import { useTipText } from "./tips";
import { TIPS_BETWEEN_ACCOUNTS_SETTING } from "./tipsSetting";

interface TipsForm {
  getValue: (key: string) => string;
  setValue: (key: string, value: string) => void;
  isDirty: (key: string) => boolean;
}

/** DavyFlix fork: Admin → General, whether tips may go to other accounts. */
export function TipsAdminField({ form }: { form: TipsForm }) {
  const text = useTipText();
  const dirty = form.isDirty(TIPS_BETWEEN_ACCOUNTS_SETTING);
  return (
    <FieldGroup label={text.adminGroup} dirty={dirty}>
      <SettingField
        label={text.adminLabel}
        type="toggle"
        dirty={dirty}
        description={text.adminDescription}
        value={form.getValue(TIPS_BETWEEN_ACCOUNTS_SETTING)}
        onChange={(value) => form.setValue(TIPS_BETWEEN_ACCOUNTS_SETTING, value)}
      />
    </FieldGroup>
  );
}
