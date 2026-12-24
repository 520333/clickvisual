import {useIntl} from "umi";

const useAlarmEnums = () => {
  const i18n = useIntl();
  const ChannelTypes = [
    { name: i18n.formatMessage({ id: "dingTalk" }), value: 1 },
    { name: i18n.formatMessage({ id: "weCom" }), value: 2 },
    { name: i18n.formatMessage({ id: "feishu" }), value: 3 },
    { name: i18n.formatMessage({ id: "slack" }), value: 4 },
    { name: "Webhook", value: 5 },
    { name: "Telegram", value: 6 },
  ];
  const AlarmStatus = [
    {
      status: 1,
      label: i18n.formatMessage({ id: "alarm.rules.state.paused" }),
      color: "#7d8085",
      icon: "icon-suspended",
    },
    {
      status: 2,
      label: i18n.formatMessage({ id: "alarm.rules.state.ok" }),
      color: "#87d068",
      icon: "icon-love-successful",
    },
    {
      status: 3,
      label: i18n.formatMessage({ id: "alarm.rules.state.alerting" }),
      color: "#b22e33",
      icon: "icon-love-failure",
    },
    {
      status: 4,
      label: i18n.formatMessage({ id: "alarm.rules.state.config" }),
      color: "#b22e33",
      icon: "icon-setting",
    },
  ];
  // Stored values are historical, so P1 is 2 rather than 1; listed from most to least urgent.
  const AlarmLevels = [
    {
      value: 2,
      name: "P1",
      label: i18n.formatMessage({ id: "alarm.rules.form.level.serious" }),
      color: "red",
    },
    {
      value: 0,
      name: "P2",
      label: i18n.formatMessage({ id: "alarm.rules.form.level.alarm" }),
      color: "orange",
    },
    {
      value: 1,
      name: "P3",
      label: i18n.formatMessage({ id: "alarm.rules.form.level.notice" }),
      color: "blue",
    },
  ];
  return { ChannelTypes, AlarmStatus, AlarmLevels };
};
export default useAlarmEnums;
