Pod::Spec.new do |s|
  s.name = 'PhoneKey'
  s.version = '1.0.0'
  s.summary = 'The key of the phone'
  s.description = 'Makes a key in the Secure Enclave and signs with it'
  s.license = 'UNLICENSED'
  s.author = 'Binas Core'
  s.homepage = 'https://github.com/benjiPro-Bayou/BinasMicrofinance-Core'
  s.platforms = { :ios => '16.4' }
  s.swift_version = '5.9'
  s.source = { :path => '.' }
  s.static_framework = true
  s.dependency 'ExpoModulesCore'
  s.source_files = '**/*.swift'
end
