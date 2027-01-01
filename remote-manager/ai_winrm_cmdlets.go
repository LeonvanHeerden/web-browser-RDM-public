package main

import "strings"

// ─── AI: THE READING CMDLETS ────────────────────────
//
// One line per cmdlet; the notation is explained at psAdd (ai_winrm_readonly.go).
//
// Left out on purpose, although their names sound like reading: Get-Credential, Get-Secret,
// Get-Laps*, Get-Tpm and Get-BitLockerVolume (secrets), Get-WindowsUpdate and Get-Certificate
// (install updates, request certificates), Get-WindowsUpdateLog, Get-GPOReport and
// Get-GPResultantSetOfPolicy (write files), Get-Job and Get-PSSession (other sessions).

func init() {
	one := func(names, pos, params string) { psAdd(names, pos, params, nil) }

	// ─── shaping ───
	one("Select-Object select", "Property", "+fed Property= ExcludeProperty= ExpandProperty= First= Last= Skip= SkipLast= SkipIndex= Index= Unique CaseInsensitive")
	one("Where-Object where ?", "Property Value", "+fed Property= Value=* EQ|IEQ NE|INE GT|IGT GE|IGE LT|ILT LE|ILE Like|ILike NotLike|INotLike Match|IMatch NotMatch|INotMatch "+
		"Contains|IContains NotContains|INotContains In|IIn NotIn|INotIn CEQ CNE CGT CGE CLT CLE CLike CNotLike CMatch CNotMatch CContains CNotContains CIn CNotIn Is IsNot Not")
	one("Sort-Object sort", "Property", "+fed Property= Descending Unique CaseSensitive Culture= Stable Top= Bottom=")
	one("Group-Object group", "Property", "+fed Property= NoElement AsString AsHashTable CaseSensitive Culture=")
	one("Measure-Object measure", "Property", "+fed Property= Sum Average Minimum Maximum StandardDeviation AllStats Line Word Character IgnoreWhiteSpace")
	one("Format-Table ft", "Property", "+fed Property= AutoSize HideTableHeaders RepeatHeader Wrap GroupBy= View= ShowError DisplayError Force Expand=")
	one("Format-List fl", "Property", "+fed Property= GroupBy= View= ShowError DisplayError Force Expand=")
	one("Format-Wide fw", "Property", "+fed Property= AutoSize Column= GroupBy= View= Force Expand=")
	one("Format-Custom", "Property", "+fed Property= Depth= GroupBy= View= Force Expand=")
	one("Get-Member gm", "Name", "+fed Name= MemberType|Type= Static View= Force")
	one("Get-Unique gu", "", "+fed AsString OnType CaseInsensitive")
	one("Out-String", "", "+fed Width= Stream NoNewline")
	one("Out-Null", "", "+fed")
	one("Out-Host oh Out-Default", "", "+fed")
	one("Write-Output echo", "InputObject", "+fed +rest InputObject=* NoEnumerate")
	one("ConvertTo-Json", "", "+fed Depth= Compress AsArray EnumsAsStrings EscapeHandling=")
	one("ConvertTo-Csv", "", "+fed Delimiter= NoTypeInformation|NTI IncludeTypeInformation|ITI UseCulture QuoteFields= UseQuotes= NoHeader")
	one("ConvertTo-Html", "Property", "+fed Property= Fragment As= Title= PreContent= PostContent=")
	one("ConvertTo-Xml", "", "+fed Depth= As= NoTypeInformation")

	// ─── files and the registry ───
	paths := "Path=/ LiteralPath|PSPath|LP=/ Filter= Include= Exclude= "
	one("Get-ChildItem gci dir ls", "Path Filter", "+files "+paths+"Recurse|S Depth= Force Name Directory|AD File|AF Hidden|AH|H ReadOnly|AR System|AS Attributes= FollowSymlink "+
		"CodeSigningCert DocumentEncryptionCert SSLServerAuthentication DnsName= Eku= ExpiringInDays=")
	one("Get-Item gi", "Path", "+files "+paths+"Force")
	one("Get-ItemProperty gp", "Path Name", "+files "+paths+"Name|PSProperty=")
	one("Get-ItemPropertyValue gpv", "Path Name", "+files "+paths+"Name|PSProperty=")
	one("Test-Path", "Path", "+files "+paths+"PathType|Type= IsValid NewerThan= OlderThan=")
	one("Resolve-Path rvpa", "Path", "+files Path=/ LiteralPath|PSPath|LP=/ Relative")
	one("Get-Acl", "Path", "+files "+paths+"Audit AllCentralAccessPolicies")
	one("Get-FileHash", "Path", "+files Path=/ LiteralPath|PSPath|LP=/ Algorithm=")
	one("Get-AuthenticodeSignature", "Path", "+files Path|FilePath=/ LiteralPath|PSPath|LP=/")
	one("Get-Content gc cat type", "Path", "+files Path=< LiteralPath|PSPath|LP=< Filter= Include= Exclude= TotalCount|First|Head= Tail|Last= ReadCount= Delimiter=* Encoding= Raw Force AsByteStream")
	one("Select-String sls", "Pattern Path", "+files Pattern=* Path=< LiteralPath|PSPath|LP=< Include= Exclude= SimpleMatch CaseSensitive NotMatch AllMatches List Quiet Raw NoEmphasis Context= Encoding= Culture=")
	one("Get-PSDrive gdr", "Name", "Name= LiteralName= PSProvider= Scope=")
	one("Get-PSProvider Get-Location gl pwd", "", "")

	// ─── the system ───
	one("Get-Service gsv", "Name", "Name|ServiceName= DisplayName= Include= Exclude= DependentServices|DS RequiredServices|SDO|ServicesDependedOn")
	one("Get-Process gps ps", "Name", "Name|ProcessName= Id|PID= IncludeUserName FileVersionInfo|FV|FVI Module")
	one("Get-WinEvent", "LogName", "LogName= ListLog= ListProvider= ProviderName= MaxEvents= FilterXPath= Oldest Force Path=/")
	one("Get-EventLog", "LogName InstanceId", "LogName|LN= Newest= After= Before= UserName= InstanceId= Index= EntryType|ET= Source|ABO= Message|MSG= AsBaseObject List AsString")
	wmi := func(c *psCall) string {
		for _, name := range []string{"classname", "query", "filter", "namespace"} {
			v := strings.ToLower(strings.Join(c.vals[name], " "))
			if strings.Contains(v, "win32_product") && !strings.Contains(v, "win32_productactivation") {
				return "Win32_Product checks and repairs every installed program: read the Uninstall keys of the registry, or use Get-Package"
			}
			if strings.Contains(v, "pingstatus") {
				return "Win32_PingStatus sends the name to a DNS server and the address"
			}
			if strings.Contains(v, `\\`) || strings.Contains(v, "//") {
				return "the class or the query names another computer or has escape characters"
			}
		}
		return ""
	}
	psAdd("Get-CimInstance gcim", "ClassName", "ClassName= Namespace= Filter= Property= Query= QueryDialect= KeyOnly Shallow OperationTimeoutSec|OT=", wmi)
	psAdd("Get-WmiObject gwmi", "ClassName Property", "ClassName|Class= Namespace|NS= Filter= Property= Query= List Recurse Amended DirectRead", wmi)
	psAdd("Get-CimClass gcls", "ClassName Namespace", "ClassName= Namespace= MethodName= PropertyName= QualifierName= Amended", wmi)
	one("Get-ComputerInfo gin", "Property", "Property=")
	one("Get-HotFix", "Id", "Id|HFID= Description=")
	one("Get-Date", "Date", "Date|LastWriteTime= Year= Month= Day= Hour= Minute= Second= Millisecond= DisplayHint= Format= UFormat= AsUTC UnixTimeSeconds=")
	one("Get-TimeZone gtz", "Name", "Name= Id= ListAvailable")
	one("Get-Uptime", "", "Since")
	one("Get-Host Get-Culture Get-UICulture Get-PSCallStack Get-ComputerRestorePoint Get-PSSnapin", "", "")
	one("Get-ExecutionPolicy", "Scope", "Scope= List")
	one("Get-Module gmo", "Name", "Name= ListAvailable All")
	one("Get-Command gcm", "Name", "Name= Module|PSSnapin= CommandType|Type= Verb= Noun= All ListImported Syntax TotalCount= ParameterName=")
	one("Get-Alias gal", "Name", "Name= Definition= Scope=")
	one("Get-Help", "Name", "Name= Category= Component= Functionality= Role= Detailed Full Examples Parameter=")
	one("Get-Counter", "Counter", "Counter= ListSet= MaxSamples= SampleInterval=")
	one("Get-LocalUser Get-LocalGroup", "Name", "+fed Name= SID=")
	one("Get-LocalGroupMember", "Group Member", "+fed Group= Name= SID= Member=")
	one("Get-ScheduledTask", "TaskName TaskPath", "TaskName= TaskPath=")
	one("Get-ScheduledTaskInfo", "TaskName TaskPath", "+fed TaskName= TaskPath=")
	one("Get-WindowsFeature", "Name", "Name=")
	one("Get-WindowsOptionalFeature", "", "Online FeatureName=")
	one("Get-WindowsCapability", "", "Online Name= LimitAccess")
	one("Get-WindowsPackage", "", "Online PackageName=")
	one("Get-WindowsDriver", "", "Online All")
	one("Get-AppxPackage", "Name", "Name= Publisher= AllUsers PackageTypeFilter=")
	one("Get-Package", "Name", "Name= ProviderName= RequiredVersion= MinimumVersion= MaximumVersion= AllVersions")
	one("Get-PnpDevice", "InstanceId", "InstanceId|DeviceId= FriendlyName= Class= Status= PresentOnly")
	one("Get-MpComputerStatus Get-MpPreference Get-MpThreatDetection Get-WBSummary Get-WBPolicy Get-SmbServerConfiguration Get-SmbClientConfiguration", "", "")
	one("Get-MpThreat", "", "ThreatID=")
	one("Get-WBJob", "", "Previous=")
	one("Get-TlsCipherSuite", "Name", "Name=")
	one("Get-Printer Get-PrinterDriver Get-PrinterPort", "Name", "Name= Full")
	one("Get-PrintJob", "PrinterName", "PrinterName= ID=")

	// ─── the network ───
	policyStore := func(c *psCall) string {
		for _, v := range c.vals["policystore"] {
			if !oneOf(strings.ToLower(v), "activestore", "persistentstore", "rsop", "systemdefaults", "staticservicestore", "configurableservicestore") {
				return "the policy store " + v + " may be on another computer"
			}
		}
		return ""
	}
	iface := "InterfaceIndex|ifIndex= InterfaceAlias|ifAlias= "
	psAdd("Get-NetIPAddress", "IPAddress", "+fed IPAddress|LocalAddress= "+iface+"AddressFamily= PrefixLength= PrefixOrigin= SuffixOrigin= Type= AddressState= SkipAsSource= PolicyStore=", policyStore)
	psAdd("Get-NetRoute", "DestinationPrefix", "+fed DestinationPrefix= "+iface+"NextHop= AddressFamily= RouteMetric= Protocol= State= Publish= PolicyStore=", policyStore)
	psAdd("Get-NetIPInterface", "InterfaceAlias", "+fed "+iface+"AddressFamily= ConnectionState= Dhcp= Forwarding= NlMtuBytes= PolicyStore=", policyStore)
	one("Get-NetIPConfiguration gip", "InterfaceAlias", "+fed "+iface+"All|AllInterfaces Detailed")
	one("Get-NetAdapter", "Name", "+fed Name|ifAlias|InterfaceAlias= InterfaceDescription|ifDesc= InterfaceIndex|ifIndex= Physical IncludeHidden")
	one("Get-NetAdapterStatistics Get-NetAdapterHardwareInfo Get-NetAdapterRss Get-NetAdapterVmq", "Name", "+fed Name|ifAlias|InterfaceAlias= InterfaceDescription|ifDesc= IncludeHidden")
	one("Get-NetAdapterAdvancedProperty", "Name", "+fed Name|ifAlias|InterfaceAlias= InterfaceDescription|ifDesc= DisplayName= RegistryKeyword= AllProperties IncludeHidden")
	one("Get-NetAdapterBinding", "Name", "+fed Name|ifAlias|InterfaceAlias= InterfaceDescription|ifDesc= ComponentID= DisplayName= AllBindings IncludeHidden")
	one("Get-NetTCPConnection", "LocalAddress LocalPort RemoteAddress RemotePort", "LocalAddress= LocalPort= RemoteAddress= RemotePort= State= OwningProcess= AppliedSetting= CreationTime= OffloadState=")
	one("Get-NetUDPEndpoint", "LocalAddress LocalPort", "LocalAddress= LocalPort= OwningProcess= CreationTime=")
	one("Get-NetNeighbor", "IPAddress", "IPAddress= "+iface+"LinkLayerAddress= State= AddressFamily=")
	one("Find-NetRoute", "RemoteIPAddress", "RemoteIPAddress= "+iface+"LocalIPAddress=")
	one("Get-NetConnectionProfile", "Name", "+fed Name= "+iface+"NetworkCategory= IPv4Connectivity= IPv6Connectivity=")
	one("Get-NetTCPSetting Get-NetUDPSetting", "SettingName", "SettingName=")
	one("Get-NetOffloadGlobalSetting Get-NetIPv4Protocol Get-NetIPv6Protocol Get-NetTCPStatistics", "", "")
	one("Get-NetLbfoTeam", "Name", "Name=")
	psAdd("Get-NetFirewallProfile", "Name", "+fed Name|Profile= All PolicyStore=", policyStore)
	psAdd("Get-NetFirewallRule", "Name", "+fed Name|ID= DisplayName= Description= DisplayGroup= Group= Enabled= Direction= Action= PolicyStore= All", policyStore)
	psAdd("Get-NetFirewallPortFilter Get-NetFirewallAddressFilter Get-NetFirewallApplicationFilter Get-NetFirewallServiceFilter Get-NetFirewallSetting", "", "+fed All PolicyStore=", policyStore)
	one("Get-DnsClient Get-DnsClientServerAddress", "InterfaceAlias", "+fed "+iface+"AddressFamily= ConnectionSpecificSuffix=")
	one("Get-DnsClientCache", "Entry", "Entry= Name|RecordName= Type|RecordType= Status= Section= Data|RecordData=")
	one("Get-DnsClientGlobalSetting Get-DnsClientNrptPolicy Get-DnsClientNrptRule", "", "")
	psAdd("Resolve-DnsName", "Name Type", "Name= Type= Server= DnsOnly CacheOnly DnssecOk DnssecCd NoHostsFile LlmnrNetbiosOnly LlmnrOnly NetbiosFallback NoIdn NoRecursion QuickTimeout TcpOnly", psLookupCmdlet)
	psAdd("Test-Connection", "ComputerName", "ComputerName|TargetName|CN|IPAddress= Count= BufferSize|Size= Delay= TimeToLive|TTL= Quiet IPv4 IPv6 Ping ResolveDestination TimeoutSeconds= Traceroute TcpPort=", psLookupCmdlet)
	psAdd("Test-NetConnection tnc", "ComputerName CommonTCPPort", "ComputerName|RemoteAddress|CN= CommonTCPPort= Port|RemotePort= TraceRoute Hops= InformationLevel= DiagnoseRouting ConstrainInterface= ConstrainSourceAddress=", psLookupCmdlet)
	one("Test-ComputerSecureChannel Test-WSMan", "", "")

	// ─── disks and shares ───
	one("Get-Volume", "DriveLetter", "+fed DriveLetter= FileSystemLabel= Path= UniqueId= ObjectId=")
	one("Get-Partition", "DiskNumber PartitionNumber", "+fed DiskNumber= PartitionNumber|Number= DriveLetter= DiskId= UniqueId=")
	one("Get-Disk", "Number", "+fed Number|DeviceId= FriendlyName= SerialNumber= UniqueId=")
	one("Get-PhysicalDisk", "FriendlyName", "+fed FriendlyName= UniqueId= SerialNumber= Usage= HealthStatus= CanPool= DeviceNumber= PhysicalLocation=")
	one("Get-StorageReliabilityCounter Get-StorageJob Get-StorageSubSystem", "", "+fed")
	one("Get-StoragePool Get-VirtualDisk", "FriendlyName", "+fed FriendlyName= UniqueId= HealthStatus= IsPrimordial=")
	one("Get-DedupStatus Get-DedupVolume", "Volume", "Volume=")
	one("Get-SmbShare", "Name", "Name= ScopeName= Special= IncludeHidden")
	one("Get-SmbShareAccess", "Name", "+fed Name= ScopeName=")
	one("Get-SmbSession", "SessionId", "SessionId= ClientUserName= IncludeHidden")
	one("Get-SmbOpenFile", "FileId", "FileId= SessionId= ClientUserName= IncludeHidden")
	one("Get-SmbConnection Get-SmbMapping", "", "")

	// ─── roles ───
	ad := "+fed +ad Identity= Filter= LDAPFilter= Properties= SearchBase= SearchScope= ResultSetSize= ResultPageSize="
	one("Get-ADUser Get-ADGroup Get-ADComputer Get-ADOrganizationalUnit Get-ADObject", "Identity", ad)
	one("Get-ADGroupMember", "Identity", "+fed +ad Identity= Recursive")
	one("Get-ADPrincipalGroupMembership Get-ADDomain Get-ADForest", "Identity", "+fed +ad Identity=")
	one("Get-ADDefaultDomainPasswordPolicy", "", "")
	one("Get-ADDomainController", "Identity", "+ad Identity= Filter=")
	one("Search-ADAccount", "", "+ad AccountDisabled AccountExpired AccountExpiring AccountInactive LockedOut PasswordExpired PasswordNeverExpires UsersOnly ComputersOnly DateTime= TimeSpan= SearchBase= SearchScope=")
	one("Get-GPO", "Guid", "Guid|Id= Name|DisplayName= All")
	one("Get-DnsServerZone", "Name", "Name|ZoneName=")
	one("Get-DnsServerForwarder", "", "")
	one("Get-DnsServerResourceRecord", "ZoneName Name", "+fed ZoneName= Name= RRType= ZoneScope=")
	one("Get-DhcpServerv4Scope Get-DhcpServerv4ScopeStatistics Get-DhcpServerv4Lease Get-DhcpServerv4Reservation Get-DhcpServerv4OptionValue", "ScopeId", "ScopeId= IPAddress= ClientId= AllLeases BadLeases All")
	one("Get-Website Get-IISSite", "Name", "Name=")
	one("Get-WebBinding", "Name", "Name= Protocol= Port= IPAddress= HostHeader=")
	one("Get-VM Get-VMReplication", "Name", "Name|VMName= Id=")
	one("Get-VMSnapshot Get-VMCheckpoint Get-VMNetworkAdapter Get-VMHardDiskDrive Get-VMProcessor Get-VMMemory", "VMName", "+fed VMName= Name= All ManagementOS")
	one("Get-VMSwitch", "Name", "Name= SwitchType=")
	one("Get-ClusterNode Get-ClusterGroup Get-ClusterResource Get-ClusterSharedVolume", "Name", "Name=")
}
