import { LoadingStatus } from "@/components/LoadingStatus";
import { SettingsSkeleton } from "@/features/settings/SettingsSkeleton";

export default function SettingsLoading() {
  return (
    <LoadingStatus>
      <SettingsSkeleton />
    </LoadingStatus>
  );
}
