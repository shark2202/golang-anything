package drivers

// RubyRecord 是 Ruby 的录制驱动。argv：源根目录、单元路径、输入用例、
// 输出用例、接收者（模块/类名；顶层方法为空）。它按调用方的方式
// require 文件，并用 send 调用方法。
const RubyRecord = `# 由 golang-anything 生成。为 record 运行原始文件。
require 'json'
require 'base64'
require 'stringio'

bench_mode = ARGV[0] == '--bench'
if bench_mode
  source_root, unit, cases_in, min_ms, receiver = ARGV[1], ARGV[2], ARGV[3], ARGV[4].to_f, ARGV[5]
else
  source_root, unit, cases_in, out, receiver = ARGV
end
$LOAD_PATH.unshift(source_root)
require File.expand_path(unit, source_root)

def dec(v)
  if v.is_a?(Array)
    v.map { |x| dec(x) }
  elsif v.is_a?(Hash)
    if v.size == 1 && v.key?('$num')
      case v['$num']
      when 'NaN' then Float::NAN
      when 'Infinity' then Float::INFINITY
      when '-Infinity' then -Float::INFINITY
      when '-0' then -0.0
      end
    elsif v.size == 1 && v.key?('$bytes')
      Base64.strict_decode64(v['$bytes'])
    else
      v.each_with_object({}) { |(k, x), o| o[k] = dec(x) }
    end
  else
    v
  end
end

def enc(v)
  case v
  when nil
    nil
  when Float
    if v.nan?
      {'$num' => 'NaN'}
    elsif v.infinite? == 1
      {'$num' => 'Infinity'}
    elsif v.infinite? == -1
      {'$num' => '-Infinity'}
    elsif v.zero? && (1.0 / v) < 0
      {'$num' => '-0'}
    else
      v
    end
  when String, Integer, TrueClass, FalseClass
    v
  when Array
    v.map { |x| enc(x) }
  when Hash
    if v.keys.all? { |k| k.is_a?(String) }
      v.each_with_object({}) { |(k, x), o| o[k] = enc(x) }
    else
      {'$repr' => v.inspect}
    end
  else
    {'$repr' => v.inspect}
  end
end

target = receiver.to_s.empty? ? Object : Object.const_get(receiver)
if bench_mode
  groups = Hash.new { |h, k| h[k] = [] }
  order = []
  File.readlines(cases_in, chomp: true).each do |line|
    next if line.strip.empty?
    call = JSON.parse(line)
    fn = call['fn']
    order << fn unless groups.key?(fn)
    groups[fn] << dec(call['args'] || [])
  end
  min_ns = [1, (min_ms * 1_000_000).to_i].max
  order.each do |fn|
    calls = groups[fn]
    calls.each { |args| begin target.send(fn, *args) rescue Exception end }
    n = 0
    start = Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond)
    while n == 0 || Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond) - start < min_ns
      calls.each do |args|
        begin target.send(fn, *args) rescue Exception end
        n += 1
      end
    end
    ns = Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond) - start
    puts JSON.generate({'fn' => fn, 'calls' => n, 'ns' => ns})
  end
  exit 0
end
File.open(out, 'w') do |f|
  File.readlines(cases_in, chomp: true).each do |line|
    next if line.strip.empty?
    call = JSON.parse(line)
    args = dec(call['args'] || [])
    before = enc(args)
    case_obj = {'fn' => call['fn'], 'args' => before}
    printed = StringIO.new
    old_stdout = $stdout
    begin
      $stdout = printed
      begin
        result = target.send(call['fn'], *args)
        case_obj['ok'] = enc(result)
      ensure
        $stdout = old_stdout
      end
    rescue Exception => e
      case_obj['err'] = e.class.name + ': ' + e.message.to_s
    ensure
      $stdout = old_stdout
      case_obj['post'] = true
      text = printed.string
      case_obj['stdout'] = text unless text.empty?
      after = enc(args)
      case_obj['args_after'] = after if JSON.generate(after) != JSON.generate(before)
    end
    f.puts(JSON.generate(case_obj))
  end
end
`
