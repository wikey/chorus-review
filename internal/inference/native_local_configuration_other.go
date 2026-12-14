//go:build !darwin && !linux

package inference

func observeNativeLocalConfiguration(NativeLocalConfiguration) LaunchSupport {
	return LaunchSupportUnobserved
}
