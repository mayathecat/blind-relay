"""The relay's infrastructure: one Lightsail instance with a static IP, its DNS,
and email alarms (docs/specs/relay-alerts-spec.md).

CDK creates the infrastructure only; scripts/deploy.sh sets up the instance.
"""

from aws_cdk import CfnOutput, Duration, Environment, RemovalPolicy, Stack
from aws_cdk import aws_lightsail as lightsail
from aws_cdk import aws_route53 as route53
from constructs import Construct

# Without RELAY_REGION. Pick the region closest to the users; some (e.g. Mumbai,
# Sydney, São Paulo) halve the transfer allowance below.
DEFAULT_REGION = "us-east-1"
INSTANCE_NAME = "relay"  # scripts/deploy.sh uses these names
STATIC_IP_NAME = "relay-ip"
BLUEPRINT = "ubuntu_24_04"
BUNDLE = "nano_3_0"  # $5, public IPv4; never an IPv6-only bundle
# The bundle's monthly transfer allowance, in and out together. Change it, and
# BUDGET_USD in budget_stack.py, with the bundle.
TRANSFER_BYTES = 1_000_000_000_000
# Daily, in UTC: before the 03:00 reboot window of unattended-upgrades.
# Backs up /var/lib/relay/state.json, the only record of relay passes.
SNAPSHOT_TIME = "02:00"


# Bytes out per 5-minute period that would use the allowance in 30 days. Every
# forwarded byte goes in and out once, so out is half of the transfer.
TRAFFIC_PACE_BYTES = TRANSFER_BYTES // 2 // (30 * 24 * 12)


def open_to_all(port: int) -> lightsail.CfnInstance.PortProperty:
    return lightsail.CfnInstance.PortProperty(
        from_port=port,
        to_port=port,
        protocol="tcp",
        cidrs=["0.0.0.0/0"],
        ipv6_cidrs=["::/0"],
    )


class RelayStack(Stack):
    def __init__(
        self,
        scope: Construct,
        construct_id: str,
        *,
        env: Environment,
        alert_email: str,
        domain: str | None = None,
        zone_id: str | None = None,
    ) -> None:
        """Without a domain, no DNS records: the relay is relay.<IP>.sslip.io."""
        if (domain is None) != (zone_id is None):
            raise ValueError("Set both RELAY_DOMAIN and RELAY_ZONE_ID, or neither.")
        super().__init__(scope, construct_id, env=env)

        instance = lightsail.CfnInstance(
            self,
            "Instance",
            instance_name=INSTANCE_NAME,
            blueprint_id=BLUEPRINT,
            bundle_id=BUNDLE,
            # Port 22 stays closed; deploy.sh opens it to the admin's IP.
            networking=lightsail.CfnInstance.NetworkingProperty(
                ports=[open_to_all(80), open_to_all(443)],
            ),
            add_ons=[
                lightsail.CfnInstance.AddOnProperty(
                    add_on_type="AutoSnapshot",
                    status="Enabled",
                    auto_snapshot_add_on_request=lightsail.CfnInstance.AutoSnapshotAddOnProperty(
                        snapshot_time_of_day=SNAPSHOT_TIME
                    ),
                )
            ],
        )

        static_ip = lightsail.CfnStaticIp(
            self,
            "StaticIp",
            static_ip_name=STATIC_IP_NAME,
            attached_to=instance.ref,  # Ref is the instance name; also orders creation
        )
        # Kept if the stack is deleted, so the address never changes by accident.
        static_ip.apply_removal_policy(RemovalPolicy.RETAIN)

        CfnOutput(self, "StaticIpAddress", value=static_ip.attr_ip_address)

        if domain is not None and zone_id is not None:
            self.add_dns(domain, zone_id, static_ip.attr_ip_address)

        contact = lightsail.CfnContactMethod(
            self, "AlertContact", protocol="Email", contact_endpoint=alert_email
        )

        def alarm(
            name: str,
            metric: str,
            operator: str,
            threshold: float,
            periods: int,
            missing: str,
        ) -> None:
            lightsail.CfnAlarm(
                self,
                name,
                alarm_name=name,
                monitored_resource_name=instance.ref,
                metric_name=metric,
                comparison_operator=operator,
                threshold=threshold,
                evaluation_periods=periods,
                datapoints_to_alarm=periods,
                treat_missing_data=missing,
                contact_protocols=["Email"],
                notification_triggers=["ALARM", "OK"],
                notification_enabled=True,
            ).add_resource_dependency(contact)

        alarm(
            "relay-down",
            "StatusCheckFailed",
            "GreaterThanOrEqualToThreshold",
            1,
            2,
            "breaching",
        )
        alarm(
            "relay-traffic",
            "NetworkOut",
            "GreaterThanThreshold",
            TRAFFIC_PACE_BYTES,
            12,
            "notBreaching",
        )
        alarm(
            "relay-cpu",
            "BurstCapacityPercentage",
            "LessThanOrEqualToThreshold",
            20,
            6,
            "notBreaching",
        )

    def add_dns(self, domain: str, zone_id: str, ip: str) -> None:
        # The domain's hosted zone, created by Route 53 at registration.
        # Imported, never created: a new zone would get other name servers.
        zone = route53.HostedZone.from_hosted_zone_attributes(
            self, "Zone", hosted_zone_id=zone_id, zone_name=domain
        )
        route53.ARecord(
            self,
            "RelayRecord",
            zone=zone,
            record_name=f"relay.{domain}",  # also in scripts/instance.sh
            target=route53.RecordTarget.from_ip_addresses(ip),
            ttl=Duration.minutes(5),
        )
        # The apex's only CAA record set: other stacks add their values here.
        # Caddy must use Let's Encrypt only (see deploy/Caddyfile).
        route53.CaaRecord(
            self,
            "Caa",
            zone=zone,
            values=[
                route53.CaaRecordValue(
                    flag=0, tag=route53.CaaTag.ISSUE, value="letsencrypt.org"
                ),  # Caddy, for the relay
                route53.CaaRecordValue(
                    flag=0, tag=route53.CaaTag.ISSUE, value="amazon.com"
                ),  # ACM, for CloudFront
                route53.CaaRecordValue(
                    flag=0, tag=route53.CaaTag.ISSUEWILD, value="amazon.com"
                ),  # wildcards from ACM only
            ],
        )
